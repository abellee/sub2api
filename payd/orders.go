package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type service struct {
	config
	db       *sql.DB
	channels map[string]provider
	client   *http.Client
}

type order struct {
	number, trade, channel, name, returnURL string
	checkout
	fen, expires int64
	paid         bool
}

type checkout struct {
	qr, payURL, returnID string
}

type receipt struct {
	trade, transaction string
	fen                int64
}

// A nil receipt with no error means the provider has not reported a payment.
type provider interface {
	create(context.Context, order, string) (checkout, error)
	query(context.Context, string) (*receipt, error)
	verify(*http.Request) (*receipt, error)
}

var (
	token          = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	amountPattern  = regexp.MustCompile(`^[0-9]{1,8}([.][0-9]{1,2})?$`)
	errInvalid     = errors.New("invalid payment")
	errConflict    = errors.New("order conflict")
	errUnavailable = errors.New("channel unavailable")
)

func parseFen(s string) (int64, error) {
	if !amountPattern.MatchString(s) {
		return 0, errInvalid
	}
	whole, part, _ := strings.Cut(s, ".")
	n, err := strconv.ParseInt(whole+(part + "00")[:2], 10, 64)
	if err != nil || n < 1 {
		return 0, errInvalid
	}
	return n, nil
}
func money(n int64) string { return fmt.Sprintf("%d.%02d", n/100, n%100) }

func openDB(path, pid string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000;
 PRAGMA journal_mode=WAL;
 PRAGMA synchronous=FULL;
 CREATE TABLE IF NOT EXISTS merchant (id INTEGER PRIMARY KEY CHECK(id=1), pid TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY CHECK(id=1), encrypted BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS orders (
   number TEXT PRIMARY KEY, trade TEXT UNIQUE NOT NULL, channel TEXT NOT NULL,
   name TEXT NOT NULL, fen INTEGER NOT NULL CHECK(fen>0), qr TEXT NOT NULL DEFAULT '',
   created INTEGER NOT NULL, expires INTEGER NOT NULL, next_check INTEGER,
   txn TEXT, paid_at INTEGER, next_notify INTEGER, attempts INTEGER NOT NULL DEFAULT 0, delivered INTEGER,
   UNIQUE(channel,txn)
 );
 CREATE TABLE IF NOT EXISTS payment_pages (
   trade TEXT PRIMARY KEY, pay_url TEXT NOT NULL, return_id TEXT UNIQUE NOT NULL, return_url TEXT NOT NULL
 );
 CREATE INDEX IF NOT EXISTS check_due ON orders(next_check) WHERE next_check IS NOT NULL;
 CREATE INDEX IF NOT EXISTS notify_due ON orders(next_notify) WHERE next_notify IS NOT NULL;`)
	if err == nil && pid != "" {
		err = bindMerchant(db, pid)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func bindMerchant(db *sql.DB, pid string) error {
	if _, err := db.Exec("INSERT OR IGNORE INTO merchant VALUES(1,?)", pid); err != nil {
		return err
	}
	var existing string
	if err := db.QueryRow("SELECT pid FROM merchant WHERE id=1").Scan(&existing); err != nil {
		return err
	}
	if existing != pid {
		return errors.New("database belongs to another PAYD_PID")
	}
	return nil
}

func (s *service) lookup(ctx context.Context, number string) (order, error) {
	var o order
	err := s.db.QueryRowContext(ctx, `SELECT number,trade,channel,name,fen,qr,expires,paid_at IS NOT NULL,
 COALESCE(pay_url,''),COALESCE(return_url,'')
 FROM orders LEFT JOIN payment_pages USING(trade) WHERE number=?`, number).Scan(&o.number, &o.trade, &o.channel, &o.name, &o.fen, &o.qr, &o.expires, &o.paid, &o.payURL, &o.returnURL)
	return o, err
}

func (s *service) create(ctx context.Context, o order) (order, error) {
	now := time.Now()
	o.trade = "pd" + rand.Text()
	o.expires = now.Add(s.lifetime).Unix()
	// Reserve before network I/O. A timeout is not proof the provider rejected the order.
	result, err := s.db.ExecContext(ctx, `INSERT INTO orders(number,trade,channel,name,fen,created,expires,next_check)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(number) DO NOTHING`, o.number, o.trade, o.channel, o.name, o.fen, now.Unix(), o.expires, now.Unix()+60)
	if err != nil {
		return o, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		prev, err := s.lookup(ctx, o.number)
		if err != nil {
			return o, err
		}
		if prev.channel != o.channel || prev.fen != o.fen || prev.name != o.name || prev.paid || prev.expires <= now.Unix() {
			return o, errConflict
		}
		if prev.payURL != "" && prev.returnURL != o.returnURL {
			return o, errConflict
		}
		if prev.qr == "" && prev.payURL == "" {
			return o, errUnavailable
		}
		return prev, nil
	}
	o.checkout, err = s.channels[o.channel].create(ctx, o, s.publicURL)
	if err != nil || (o.qr == "" && o.payURL == "") {
		return o, errUnavailable
	}
	ctx = context.WithoutCancel(ctx)
	if o.payURL != "" {
		_, err = s.db.ExecContext(ctx, `INSERT INTO payment_pages(trade,pay_url,return_id,return_url) VALUES(?,?,?,?)`, o.trade, o.payURL, o.returnID, o.returnURL)
	} else {
		_, err = s.db.ExecContext(ctx, "UPDATE orders SET qr=? WHERE trade=?", o.qr, o.trade)
	}
	return o, err
}

// Claim the page and read its destination in the same committed statement.
// A browser may return before the asynchronous notification records txn.
// The used: prefix is outside the token alphabet. Keep the checkout for order retries.
func (s *service) consumeReturn(ctx context.Context, id string, payment *receipt) (string, error) {
	if !token.MatchString(id) {
		return "", sql.ErrNoRows
	}
	var dest string
	err := s.db.QueryRowContext(ctx, `UPDATE payment_pages SET return_id='used:'||trade
 WHERE return_id=? AND trade=? AND EXISTS (
   SELECT 1 FROM orders WHERE orders.trade=payment_pages.trade AND channel='alipay'
     AND fen=? AND (txn IS NULL OR txn=?) AND expires+300>unixepoch()
 ) RETURNING return_url`, id, payment.trade, payment.fen, payment.transaction).Scan(&dest)
	return dest, err
}

// Both callbacks and queries commit the same transition. A replay must match
// the original transaction and must never requeue an acknowledged notification.
func (s *service) settle(ctx context.Context, channel string, r *receipt) error {
	if r.transaction == "" {
		return errInvalid
	}
	result, err := s.db.ExecContext(ctx, `UPDATE orders SET txn=?,paid_at=unixepoch(),next_notify=unixepoch(),next_check=NULL
 WHERE trade=? AND channel=? AND fen=? AND txn IS NULL`, r.transaction, r.trade, channel, r.fen)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 1 {
		return nil
	}
	var match bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE trade=? AND channel=? AND fen=? AND txn=?)`, r.trade, channel, r.fen, r.transaction).Scan(&match)
	if err != nil {
		return err
	}
	if !match {
		return errInvalid
	}
	return nil
}

func (s *service) refresh(ctx context.Context, o order) error {
	p := s.channels[o.channel]
	if p == nil {
		return errUnavailable
	}
	r, err := p.query(ctx, o.trade)
	if err != nil {
		return errUnavailable
	}
	if r == nil {
		return nil
	}
	if r.trade != o.trade {
		return errInvalid
	}
	return s.settle(ctx, o.channel, r)
}
