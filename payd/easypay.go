package main

import (
	"crypto/hmac"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

// EasyPay's legacy wire format is confined to the private merchant interface.
func sign(v url.Values, key string) string {
	var keys []string
	for k := range v {
		if k != "sign" && k != "sign_type" && v.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + v.Get(k)
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + key))
	return hex.EncodeToString(sum[:])
}

func (s *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if s.db.PingContext(r.Context()) != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /mapi.php", s.createAPI)
	mux.HandleFunc("POST /api.php", s.queryAPI)
	mux.HandleFunc("POST /notify/{channel}", s.notify)
	mux.HandleFunc("GET /return/alipay/{id}", s.returnAlipay)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func form(r *http.Request) (url.Values, error) {
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	for _, a := range r.PostForm {
		if len(a) != 1 {
			return nil, errInvalid
		}
	}
	return r.PostForm, nil
}

func respond(w http.ResponseWriter, status int, data map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]any{"code": -1, "msg": msg})
}

func (s *service) createAPI(w http.ResponseWriter, r *http.Request) {
	v, err := form(r)
	if err != nil || v.Get("pid") != s.pid || v.Get("sign_type") != "MD5" || !hmac.Equal([]byte(v.Get("sign")), []byte(sign(v, s.key))) {
		fail(w, 403, "invalid signature")
		return
	}
	for k := range v {
		switch k {
		case "pid", "type", "out_trade_no", "name", "money", "notify_url", "return_url", "clientip", "cid", "device", "sign", "sign_type":
		default:
			fail(w, 400, "unsupported field")
			return
		}
	}
	o := order{number: v.Get("out_trade_no"), channel: v.Get("type"), name: v.Get("name")}
	o.fen, err = parseFen(v.Get("money"))
	if err != nil || !token.MatchString(o.number) || s.channels[o.channel] == nil || v.Get("notify_url") != s.notifyURL || !utf8.ValidString(o.name) || strings.TrimSpace(o.name) == "" || len(o.name) > 127 {
		fail(w, 400, "invalid order")
		return
	}
	if a, ok := s.channels[o.channel].(*aliChannel); ok && a.mode == "page" {
		// Use only the result page from the authenticated merchant request.
		dest, parseErr := url.Parse(v.Get("return_url"))
		if parseErr != nil || dest.Scheme != "https" || dest.Hostname() == "" || dest.User != nil || dest.Path != "/payment/result" || dest.Fragment != "" {
			fail(w, 400, "invalid payment result URL")
			return
		}
		q := dest.Query()
		if q.Has("out_trade_no") && q.Get("out_trade_no") != o.number {
			fail(w, 400, "wrong return order")
			return
		}
		q.Set("out_trade_no", o.number)
		dest.RawQuery = q.Encode()
		o.returnURL = dest.String()
	}
	o, err = s.create(r.Context(), o)
	if err == errConflict {
		fail(w, 409, "order changed, paid or expired")
		return
	}
	if err != nil {
		fail(w, 503, "payment not ready, query this order")
		return
	}
	data := map[string]any{"code": 1, "trade_no": o.trade}
	if o.payURL != "" {
		data["payurl"] = o.payURL
	} else {
		data["qrcode"] = o.qr
	}
	respond(w, 200, data)
}

// Alipay appends its own out_trade_no. Keep it separate from the gateway's
// order number and never treat a browser navigation as proof of payment.
func (s *service) returnAlipay(w http.ResponseWriter, r *http.Request) {
	var dest string
	err := s.db.QueryRowContext(r.Context(), `SELECT return_url FROM payment_pages JOIN orders USING(trade)
 WHERE return_id=? AND expires+3600>=unixepoch()`, r.PathValue("id")).Scan(&dest)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (s *service) queryAPI(w http.ResponseWriter, r *http.Request) {
	// Sub2API duplicates order lookup fields in the URL. Only use the body for credentials.
	v, err := form(r)
	if err != nil || v.Get("pid") != s.pid || !hmac.Equal([]byte(v.Get("key")), []byte(s.key)) {
		fail(w, 403, "invalid credentials")
		return
	}
	if v.Get("act") != "order" || (r.URL.Query().Has("act") && r.URL.Query().Get("act") != "order") {
		fail(w, 400, "unsupported action")
		return
	}
	ctx := r.Context()
	o, err := s.lookup(ctx, v.Get("out_trade_no"))
	if err != nil {
		fail(w, 404, "order not found")
		return
	}
	if !o.paid {
		err = s.refresh(ctx, o)
		current, readErr := s.lookup(ctx, o.number)
		if readErr != nil || (err != nil && !current.paid) {
			fail(w, 503, "query unavailable")
			return
		}
		o = current
	}
	status := 0
	if o.paid {
		status = 1
	}
	respond(w, 200, map[string]any{"code": 1, "pid": s.pid, "out_trade_no": o.number, "trade_no": o.trade, "type": o.channel, "status": status, "money": money(o.fen)})
}

func (s *service) notify(w http.ResponseWriter, r *http.Request) {
	channel := r.PathValue("channel")
	p := s.channels[channel]
	if p == nil {
		http.NotFound(w, r)
		return
	}
	receipt, err := p.verify(r)
	if err != nil {
		http.Error(w, "invalid notification", 400)
		return
	}
	if receipt != nil {
		if err = s.settle(r.Context(), channel, receipt); err != nil {
			http.Error(w, "payment not recorded", 500)
			return
		}
	}
	if channel == "wxpay" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Write([]byte("success"))
}
