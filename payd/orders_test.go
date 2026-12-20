package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeChannel struct {
	calls     atomic.Int32
	result    *receipt
	createErr error
}

func (f *fakeChannel) create(_ context.Context, o order, _ string) (checkout, error) {
	f.calls.Add(1)
	return checkout{qr: "qr:" + o.trade}, f.createErr
}
func (f *fakeChannel) query(context.Context, string) (*receipt, error) { return f.result, nil }
func (f *fakeChannel) verify(*http.Request) (*receipt, error)          { return f.result, nil }

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func testService(t *testing.T) (*service, *fakeChannel) {
	t.Helper()
	c := config{pid: "1001", key: strings.Repeat("k", 32), database: filepath.Join(t.TempDir(), "test.db"), publicURL: "https://pay.example.com", notifyURL: "https://console.example.com/notify", lifetime: time.Minute * 30}
	db, err := openDB(c.database, c.pid)
	check(t, err)
	f := &fakeChannel{}
	s := &service{config: c, db: db, channels: map[string]provider{"alipay": f, "wxpay": f}, client: http.DefaultClient}
	t.Cleanup(func() { s.db.Close() })
	return s, f
}
func sample() order { return order{number: "sub2_test", channel: "alipay", name: "充值", fen: 121} }
func post(path string, v url.Values) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}
func call(s *service, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.routes().ServeHTTP(w, r)
	return w
}
func TestMoney(t *testing.T) {
	for input, want := range map[string]int64{"0.01": 1, "1": 100, "1.2": 120, "99999999.99": 9999999999} {
		n, err := parseFen(input)
		check(t, err)
		if n != want {
			t.Fatal(input, n)
		}
		got, err := parseFen(money(n))
		check(t, err)
		if got != want {
			t.Fatal(got)
		}
	}
	for _, v := range []string{"0", "0.00", "-1", "1.000", "NaN", "1e5", " 1", "0.009", "99999999999999999999"} {
		if _, err := parseFen(v); err == nil {
			t.Fatal(v)
		}
	}
}
func TestMerchantAPI(t *testing.T) {
	s, f := testService(t)
	v := url.Values{"pid": {s.pid}, "sign_type": {"MD5"}, "type": {"alipay"}, "name": {"充值"}, "money": {"1.21"}, "notify_url": {s.notifyURL}, "out_trade_no": {"sub2_test"}, "return_url": {"https://example.com/result?a=1&b=2"}}
	send := func(want int) {
		t.Helper()
		w := call(s, post("/mapi.php", v))
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	send(403)
	v.Set("notify_url", "https://other.example.com")
	v.Set("sign", sign(v, s.key))
	send(400)
	v.Set("notify_url", s.notifyURL)
	v.Set("sign", sign(v, s.key))
	v.Add("money", "2")
	send(403)
	v.Set("money", "2")
	send(403)
	v.Set("money", "1.21")
	send(200)
	send(200)
	v.Set("money", "2")
	v.Set("sign", sign(v, s.key))
	send(409)
	if f.calls.Load() != 1 {
		t.Fatal("repeated create")
	}
	q := url.Values{"pid": {s.pid}, "act": {"order"}, "out_trade_no": {"sub2_test"}}
	if call(s, post("/api.php", q)).Code != 403 {
		t.Fatal("missing key")
	}
	q.Set("key", s.key)
	if call(s, post("/api.php?act=refund", q)).Code != 400 {
		t.Fatal("unexpected refund")
	}
	query := func() *httptest.ResponseRecorder { return call(s, post("/api.php?"+q.Encode(), q)) }
	if !strings.Contains(query().Body.String(), `"status":0`) {
		t.Fatal("not pending")
	}
	o, err := s.lookup(t.Context(), "sub2_test")
	check(t, err)
	f.result = &receipt{"other", "tx", 121}
	if query().Code != 503 {
		t.Fatal("wrong order")
	}
	f.result.trade = o.trade
	if !strings.Contains(query().Body.String(), `"status":1`) {
		t.Fatal("not paid")
	}
}
func TestConcurrentCreateAndSettle(t *testing.T) {
	s, f := testService(t)
	ctx := t.Context()
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			_, err := s.create(ctx, sample())
			if err != nil && err != errUnavailable {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if f.calls.Load() != 1 {
		t.Fatal("duplicate create")
	}
	o, err := s.lookup(ctx, sample().number)
	check(t, err)
	r := &receipt{o.trade, "txn", o.fen}
	if s.settle(ctx, "wxpay", r) == nil || s.settle(ctx, o.channel, &receipt{o.trade, "txn", 122}) == nil {
		t.Fatal("wrong channel or amount")
	}
	for range 12 {
		wg.Go(func() {
			if err := s.settle(ctx, o.channel, r); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if s.settle(ctx, o.channel, &receipt{o.trade, "different", o.fen}) == nil {
		t.Fatal("conflicting transaction")
	}
	next := sample()
	next.number = "second"
	second, err := s.create(ctx, next)
	check(t, err)
	if s.settle(ctx, o.channel, &receipt{second.trade, "txn", o.fen}) == nil {
		t.Fatal("transaction reused")
	}
}
func TestRecoveryAndDelivery(t *testing.T) {
	s, f := testService(t)
	ctx := t.Context()
	f.createErr = context.DeadlineExceeded
	for range 2 {
		if _, err := s.create(ctx, sample()); err != errUnavailable {
			t.Fatal(err)
		}
	}
	if f.calls.Load() != 1 {
		t.Fatal("retried uncertain create")
	}
	o, err := s.lookup(ctx, sample().number)
	check(t, err)
	f.result = &receipt{o.trade, "txn", o.fen}
	_, err = s.db.Exec("UPDATE orders SET next_check=0")
	check(t, err)
	check(t, s.reconcile(ctx))
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := form(r)
		if err != nil || v.Get("sign") != sign(v, s.key) || v.Get("money") != "1.21" || v.Get("trade_no") != o.trade {
			t.Error("bad notification")
		}
		if sent.Add(1) == 1 {
			w.Write([]byte("pending"))
			return
		}
		w.Write([]byte("success"))
	}))
	defer server.Close()
	s.notifyURL = server.URL
	check(t, s.deliver(ctx))
	if !errors.Is(s.deliver(ctx), sql.ErrNoRows) {
		t.Fatal("missing backoff")
	}
	check(t, s.db.Close())
	if other, err := openDB(s.database, "foreign"); err == nil {
		other.Close()
		t.Fatal("merchant changed")
	}
	s.db, err = openDB(s.database, s.pid)
	check(t, err)
	_, err = s.db.Exec("UPDATE orders SET next_notify=0 WHERE next_notify IS NOT NULL")
	check(t, err)
	check(t, s.deliver(ctx))
	check(t, s.settle(ctx, o.channel, f.result))
	if !errors.Is(s.deliver(ctx), sql.ErrNoRows) || sent.Load() != 2 {
		t.Fatal("replayed delivery")
	}
}
