package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Single-instance service. Keep delivery independent from slower channel queries.
func (s *service) work(ctx context.Context, job func(context.Context) error) {
	for ctx.Err() == nil {
		err := job(ctx)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			log.Printf("payment job failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// Recover missed notifications, including when a provider accepted a request
// but the connection failed before returning the QR code.
func (s *service) reconcile(ctx context.Context) error {
	var o order
	err := s.db.QueryRowContext(ctx, `UPDATE orders SET next_check=CASE WHEN unixepoch()<expires+3600 THEN unixepoch()+300 END
 WHERE number=(SELECT number FROM orders WHERE next_check<=unixepoch() ORDER BY next_check LIMIT 1)
 RETURNING number,trade,channel`).Scan(&o.number, &o.trade, &o.channel)
	if err != nil {
		return err
	}
	return s.refresh(ctx, o)
}

func (s *service) deliver(ctx context.Context) error {
	var o order
	var attempts int
	err := s.db.QueryRowContext(ctx, `SELECT number,trade,channel,fen,attempts FROM orders WHERE next_notify<=unixepoch() ORDER BY next_notify LIMIT 1`).Scan(&o.number, &o.trade, &o.channel, &o.fen, &attempts)
	if err != nil {
		return err
	}
	if s.postPaid(ctx, o) {
		_, err = s.db.ExecContext(ctx, `UPDATE orders SET delivered=unixepoch(),next_notify=NULL,attempts=attempts+1 WHERE number=?`, o.number)
	} else {
		delay := min(5<<min(attempts, 10), 3600)
		log.Printf("notification for %s not acknowledged, retry in %ds", o.number, delay)
		_, err = s.db.ExecContext(ctx, `UPDATE orders SET next_notify=unixepoch()+?,attempts=attempts+1 WHERE number=?`, delay, o.number)
	}
	return err
}

func (s *service) postPaid(ctx context.Context, o order) bool {
	v := url.Values{"pid": {s.pid}, "trade_no": {o.trade}, "out_trade_no": {o.number}, "type": {o.channel}, "money": {money(o.fen)}, "trade_status": {"TRADE_SUCCESS"}, "sign_type": {"MD5"}}
	v.Set("sign", sign(v, s.key))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.notifyURL, strings.NewReader(v.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65))
	return err == nil && resp.StatusCode == 200 && len(body) <= 64 && strings.TrimSpace(string(body)) == "success"
}
