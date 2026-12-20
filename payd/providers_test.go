package main

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise both SDKs with ephemeral signing keys and an in-memory transport.
type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func signRSA(t *testing.T, k *rsa.PrivateKey, s string) string {
	t.Helper()
	hash := sha256.Sum256([]byte(s))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, hash[:])
	check(t, err)
	return base64.StdEncoding.EncodeToString(sig)
}
func testKeys(t *testing.T, channel string) *rsa.PrivateKey {
	t.Helper()
	dir := t.TempDir()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	check(t, err)
	private, err := x509.MarshalPKCS8PrivateKey(k)
	check(t, err)
	public, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	check(t, err)
	for name, b := range map[string][]byte{"PRIVATE": private, "PUBLIC": public} {
		file := filepath.Join(dir, name+".pem")
		check(t, os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: name + " KEY", Bytes: b}), 0600))
		t.Setenv("PAYD_"+channel+"_"+name+"_KEY_FILE", file)
	}
	return k
}
func TestAlipayPrecreate(t *testing.T) {
	t.Setenv("PAYD_ALIPAY_AES_KEY_FILE", "")
	t.Setenv("PAYD_ALIPAY_MODE", "precreate")
	s, _ := testService(t)
	k := testKeys(t, "ALIPAY")
	t.Setenv("PAYD_ALIPAY_SELLER_ID", "seller")
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		check(t, r.ParseForm())
		var biz map[string]any
		check(t, json.Unmarshal([]byte(r.Form.Get("biz_content")), &biz))
		method := r.Form.Get("method")
		data := map[string]any{"code": "10000", "out_trade_no": biz["out_trade_no"]}
		switch method {
		case "alipay.trade.precreate":
			if biz["total_amount"] != "1.21" || r.Form.Get("notify_url") != s.publicURL+"/notify/alipay" || biz["seller_id"] != "seller" {
				t.Fatal(biz)
			}
			data["qr_code"] = "https://qr.example.com/1"
		case "alipay.trade.query":
			data["trade_status"] = "WAIT_BUYER_PAY"
		default:
			t.Fatal(method)
		}
		body, err := json.Marshal(data)
		check(t, err)
		return response(fmt.Sprintf(`{"%s_response":%s,"sign":"%s"}`, strings.ReplaceAll(method, ".", "_"), body, signRSA(t, k, string(body)))), nil
	})}
	p, err := newAlipay(channelSettings(t, "alipay"), client)
	check(t, err)
	s.channels["alipay"] = p
	o, err := s.create(t.Context(), sample())
	check(t, err)
	if o.qr != "https://qr.example.com/1" {
		t.Fatal(o)
	}
	check(t, s.refresh(t.Context(), o))
	send := func(seller string, tamper bool) int {
		v := url.Values{"app_id": {"app"}, "seller_id": {seller}, "out_trade_no": {o.trade}, "trade_no": {"txn"}, "trade_status": {"TRADE_SUCCESS"}, "total_amount": {"1.21"}}
		v.Set("sign", signRSA(t, k, v.Encode()))
		v.Set("sign_type", "RSA2")
		if tamper {
			v.Set("trade_no", "changed")
		}
		return call(s, post("/notify/alipay", v)).Code
	}
	if send("other", false) != 400 || send("seller", true) != 400 || send("seller", false) != 200 {
		t.Fatal("Alipay notification")
	}
	got, err := s.lookup(t.Context(), o.number)
	check(t, err)
	if !got.paid {
		t.Fatal(got)
	}
}

func TestWechat(t *testing.T) {
	s, _ := testService(t)
	k := testKeys(t, "WXPAY")
	key := []byte(strings.Repeat("a", 32))
	path := filepath.Join(t.TempDir(), "v3")
	check(t, os.WriteFile(path, key, 0600))
	t.Setenv("PAYD_WXPAY_API_V3_KEY_FILE", path)
	t.Setenv("PAYD_WXPAY_CERT_SERIAL", "serial")
	t.Setenv("PAYD_WXPAY_PUBLIC_KEY_ID", "platform")
	t.Setenv("PAYD_WXPAY_MCH_ID", "merchant")
	headers := func(h http.Header, body string) {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		h.Set("Wechatpay-Serial", "platform")
		h.Set("Wechatpay-Timestamp", ts)
		h.Set("Wechatpay-Nonce", "nonce")
		h.Set("Wechatpay-Signature", signRSA(t, k, ts+"\nnonce\n"+body+"\n"))
	}
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		body := `{"code_url":"weixin://qr"}`
		if r.Method == "POST" {
			var v struct {
				Amount struct{ Total int }
				Notify string `json:"notify_url"`
			}
			check(t, json.NewDecoder(r.Body).Decode(&v))
			if v.Amount.Total != 121 || v.Notify != s.publicURL+"/notify/wxpay" {
				t.Fatal(v)
			}
		} else {
			body = `{"appid":"app","mchid":"merchant","trade_state":"NOTPAY"}`
		}
		resp := response(body)
		headers(resp.Header, body)
		return resp, nil
	})}
	p, err := newWechat(channelSettings(t, "wxpay"), client)
	check(t, err)
	s.channels["wxpay"] = p
	input := sample()
	input.channel = "wxpay"
	o, err := s.create(t.Context(), input)
	check(t, err)
	if o.qr != "weixin://qr" {
		t.Fatal(o)
	}
	check(t, s.refresh(t.Context(), o))
	block, err := aes.NewCipher(key)
	check(t, err)
	send := func(currency string, tamper bool) int {
		tx := fmt.Sprintf(`{"appid":"app","mchid":"merchant","trade_state":"SUCCESS","out_trade_no":"%s","transaction_id":"txn","amount":{"total":121,"currency":"%s"}}`, o.trade, currency)
		// The API carries a printable nonce separately from the ciphertext.
		standard, err := cipher.NewGCM(block)
		check(t, err)
		nonce := rand.Text()[:12]
		raw := standard.Seal(nil, []byte(nonce), []byte(tx), []byte("transaction"))
		body := fmt.Sprintf(`{"event_type":"TRANSACTION.SUCCESS","resource":{"algorithm":"AEAD_AES_256_GCM","nonce":"%s","associated_data":"transaction","ciphertext":"%s"}}`, nonce, base64.StdEncoding.EncodeToString(raw))
		req := httptest.NewRequest("POST", "/notify/wxpay", strings.NewReader(body))
		headers(req.Header, body)
		if tamper {
			req.Header.Set("Wechatpay-Nonce", "changed")
		}
		return call(s, req).Code
	}
	if send("USD", false) != 400 || send("CNY", true) != 400 || send("CNY", false) != 204 {
		t.Fatal("WeChat notification")
	}
	got, err := s.lookup(t.Context(), o.number)
	check(t, err)
	if !got.paid {
		t.Fatal(got)
	}
}

func pageChannel(t *testing.T) (provider, *rsa.PrivateKey) {
	t.Helper()
	k := testKeys(t, "ALIPAY")
	t.Setenv("PAYD_ALIPAY_AES_KEY_FILE", "")
	t.Setenv("PAYD_ALIPAY_MODE", "")
	t.Setenv("PAYD_ALIPAY_SELLER_ID", "seller")
	p, err := newAlipay(channelSettings(t, "alipay"), &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("page creation must only sign the URL locally")
		return nil, errInvalid
	})})
	check(t, err)
	return p, k
}

func TestAlipayPage(t *testing.T) {
	s, _ := testService(t)
	channel, key := pageChannel(t)
	s.channels["alipay"] = channel
	v := url.Values{"pid": {s.pid}, "sign_type": {"MD5"}, "type": {"alipay"}, "name": {"充值"}, "money": {"1.21"}, "notify_url": {s.notifyURL}, "out_trade_no": {"sub2_test"}}
	var qrPage string
	send := func(dest string, want int) string {
		t.Helper()
		v.Set("return_url", dest)
		v.Set("sign", sign(v, s.key))
		w := call(s, post("/mapi.php", v))
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
		if want != 200 {
			return ""
		}
		var data map[string]any
		check(t, json.Unmarshal(w.Body.Bytes(), &data))
		if _, ok := data["qrcode"]; ok {
			t.Fatal("page checkout returned a QR code")
		}
		qrPage, _ = data["alipay_qr_page_url"].(string)
		return data["payurl"].(string)
	}
	dest := "https://console.example.com/payment/result?order_id=42&out_trade_no=sub2_test&resume_token=opaque&status=success"
	send("http://console.example.com/payment/result", 400)
	send("https://console.example.com/payment/result?out_trade_no=other", 400)
	send("https://console.example.com/elsewhere", 400)
	page := send(dest, 200)
	if send(dest, 200) != page {
		t.Fatal("checkout link changed on retry")
	}
	send(dest+"&unexpected=1", 409)
	u, err := url.Parse(page)
	check(t, err)
	q := u.Query()
	if u.Scheme != "https" || u.Host != "openapi.alipay.com" || q.Get("method") != "alipay.trade.page.pay" || q.Get("sign") == "" || q.Get("sign_type") != "RSA2" || q.Get("notify_url") != s.publicURL+"/notify/alipay" || strings.Contains(page, "opaque") {
		t.Fatal("invalid page request")
	}
	o, err := s.lookup(t.Context(), "sub2_test")
	check(t, err)
	var biz map[string]any
	check(t, json.Unmarshal([]byte(q.Get("biz_content")), &biz))
	if biz["product_code"] != "FAST_INSTANT_TRADE_PAY" || biz["out_trade_no"] != o.trade || biz["total_amount"] != "1.21" || biz["seller_id"] != "seller" || biz["time_expire"] != time.Unix(o.expires, 0).In(china).Format(time.DateTime) {
		t.Fatal(biz)
	}
	qrURL, err := url.Parse(qrPage)
	check(t, err)
	qrQuery := qrURL.Query()
	var qrBiz map[string]any
	check(t, json.Unmarshal([]byte(qrQuery.Get("biz_content")), &qrBiz))
	if qrURL.Scheme != u.Scheme || qrURL.Host != u.Host || qrURL.Path != "/gateway.do" ||
		qrQuery.Get("method") != q.Get("method") || qrQuery.Get("sign") == "" ||
		qrQuery.Get("notify_url") != q.Get("notify_url") || qrQuery.Get("return_url") != "" ||
		qrBiz["qr_pay_mode"] != "4" || qrBiz["qrcode_width"] != "220" || biz["qr_pay_mode"] != nil {
		t.Fatal("invalid embedded QR page")
	}
	for _, field := range []string{"out_trade_no", "total_amount", "seller_id", "time_expire", "product_code"} {
		if qrBiz[field] != biz[field] {
			t.Fatalf("embedded page differs from normal checkout on %s", field)
		}
	}
	v.Set("device", "mobile")
	if send(dest, 200) != page || qrPage != "" {
		t.Fatal("mobile checkout must only use the normal pay URL")
	}
	back := q.Get("return_url")
	if !strings.HasPrefix(back, s.publicURL+"/return/alipay/") {
		t.Fatal(back)
	}
	check(t, s.db.Close())
	s.db, err = openDB(s.database, s.pid)
	check(t, err)
	visit := func(path string) *httptest.ResponseRecorder { return call(s, httptest.NewRequest("GET", path, nil)) }
	signed := signedReturn(t, key, o.trade, nil)
	if strings.Contains(o.returnURL, "opaque") {
		t.Fatal("saved resume token")
	}
	if visit(back).Code != 400 || visit(back+signed+"&out_trade_no=other").Code != 400 {
		t.Fatal("invalid return accepted")
	}
	if call(s, httptest.NewRequest("HEAD", back+signed, nil)).Code != 405 {
		t.Fatal("HEAD allowed")
	}
	w := visit(back + signed)
	if w.Code != 303 || w.Header().Get("Location") != "https://console.example.com/payment/result?order_id=42" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal(w.Code, w.Header())
	}
	after, err := s.lookup(t.Context(), o.number)
	check(t, err)
	if after.paid || after.payURL != page {
		t.Fatal("browser return changed the payment or checkout")
	}
	if visit(back+signed).Code != 410 {
		t.Fatal("replay accepted")
	}
	check(t, s.db.Close())
	s.db, err = openDB(s.database, s.pid)
	check(t, err)
	if visit(back+signed).Code != 410 {
		t.Fatal("replay accepted after restart")
	}
	check(t, s.settle(t.Context(), "alipay", &receipt{o.trade, "txn", 121}))
	after, err = s.lookup(t.Context(), o.number)
	check(t, err)
	if !after.paid {
		t.Fatal("browser return prevented later settlement")
	}
}

func channelSettings(t *testing.T, channel string) settings {
	t.Helper()
	t.Setenv("PAYD_PID", "1001")
	t.Setenv("PAYD_PUBLIC_URL", "https://pay.example.com")
	t.Setenv("PAYD_NOTIFY_URL", "https://console.example.com/api/v1/payment/webhook/easypay")
	t.Setenv("PAYD_TTL", "30m")
	t.Setenv("PAYD_ALIPAY_APP_ID", "")
	t.Setenv("PAYD_WXPAY_APP_ID", "")
	t.Setenv("PAYD_"+strings.ToUpper(channel)+"_APP_ID", "app")
	path := filepath.Join(t.TempDir(), "key")
	check(t, os.WriteFile(path, []byte(strings.Repeat("m", 32)), 0600))
	t.Setenv("PAYD_KEY_FILE", path)
	c, err := environmentSettings()
	check(t, err)
	return c
}

func signedReturn(t *testing.T, k *rsa.PrivateKey, trade string, override map[string]string) string {
	t.Helper()
	v := url.Values{"method": {"alipay.trade.page.pay.return"}, "app_id": {"app"}, "seller_id": {"seller"}, "out_trade_no": {trade}, "trade_no": {"txn"}, "total_amount": {"1.21"}, "timestamp": {time.Now().In(china).Format(time.DateTime)}}
	for name, value := range override {
		v.Set(name, value)
	}
	var pairs []string
	for key, values := range v {
		pairs = append(pairs, key+"="+values[0])
	}
	slices.Sort(pairs)
	v.Set("sign", signRSA(t, k, strings.Join(pairs, "&")))
	v.Set("sign_type", "RSA2")
	return "?" + v.Encode()
}

func TestAlipayReturnOnce(t *testing.T) {
	s, _ := testService(t)
	a, k := pageChannel(t)
	s.channels["alipay"] = a
	in := sample()
	in.returnURL = "https://console.example.com/payment/result"
	o, err := s.create(t.Context(), in)
	check(t, err)
	path := "/return/alipay/" + o.returnID
	visit := func(q string) *httptest.ResponseRecorder { return call(s, httptest.NewRequest("GET", path+q, nil)) }
	valid := signedReturn(t, k, o.trade, nil)
	if visit(strings.Replace(valid, "1.21", "1.22", 1)).Code != 400 {
		t.Fatal("signature tampering")
	}
	for field, value := range map[string]string{"app_id": "other", "seller_id": "other", "method": "other", "timestamp": time.Now().Add(-6 * time.Minute).In(china).Format(time.DateTime)} {
		if visit(signedReturn(t, k, o.trade, map[string]string{field: value})).Code != 400 {
			t.Fatal(field)
		}
	}
	for field, value := range map[string]string{"out_trade_no": "other", "total_amount": "1.23"} {
		if visit(signedReturn(t, k, o.trade, map[string]string{field: value})).Code != 410 {
			t.Fatal(field)
		}
	}
	check(t, s.settle(t.Context(), o.channel, &receipt{o.trade, "txn", 121}))
	if visit(signedReturn(t, k, o.trade, map[string]string{"trade_no": "other"})).Code != 410 {
		t.Fatal("wrong transaction")
	}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 16 {
		wg.Go(func() {
			w := visit(valid)
			switch w.Code {
			case 303:
				accepted.Add(1)
				if w.Header().Get("Location") != "https://console.example.com/orders" {
					t.Error("wrong fallback")
				}
			case 410:
			default:
				t.Error(w.Code)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatal(accepted.Load())
	}
	in.number = "expired"
	o, err = s.create(t.Context(), in)
	check(t, err)
	path = "/return/alipay/" + o.returnID
	_, err = s.db.Exec("UPDATE orders SET expires=unixepoch()-301 WHERE number='expired'")
	check(t, err)
	if visit(signedReturn(t, k, o.trade, nil)).Code != 410 {
		t.Fatal("expired page accepted")
	}
}

func TestAlipayAES(t *testing.T) {
	_, k := pageChannel(t)
	cfg := channelSettings(t, "alipay")
	cfg.Config.AES = true
	cfg.Secrets["alipay_aes_key"] = "bad"
	if _, err := newAlipay(cfg, http.DefaultClient); err == nil {
		t.Fatal("bad AES key accepted")
	}
	key := make([]byte, 16)
	_, err := rand.Read(key)
	check(t, err)
	cfg.Secrets["alipay_aes_key"] = base64.StdEncoding.EncodeToString(key)
	block, err := aes.NewCipher(key)
	check(t, err)
	iv := make([]byte, 16)
	inspect := func(q url.Values) {
		if q.Get("encrypt_type") != "AES" || q.Get("sign_type") != "RSA2" || q.Get("sign") == "" {
			t.Fatal("missing encryption or signature")
		}
		b, err := base64.StdEncoding.DecodeString(q.Get("biz_content"))
		check(t, err)
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(b, b)
		var data map[string]any
		check(t, json.Unmarshal(b[:len(b)-int(b[len(b)-1])], &data))
		if data["out_trade_no"] != "test_trade" {
			t.Fatal(data)
		}
	}
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		check(t, r.ParseForm())
		inspect(r.Form)
		body := []byte(`{"code":"10000","trade_status":"TRADE_SUCCESS","out_trade_no":"test_trade","trade_no":"txn","total_amount":"1.21"}`)
		n := 16 - len(body)%16
		body = append(body, bytes.Repeat([]byte{byte(n)}, n)...)
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(body, body)
		raw := strconv.Quote(base64.StdEncoding.EncodeToString(body))
		return response(fmt.Sprintf(`{"alipay_trade_query_response":%s,"sign":"%s"}`, raw, signRSA(t, k, raw))), nil
	})}
	a, err := newAlipay(cfg, client)
	check(t, err)
	o := sample()
	o.trade = "test_trade"
	o.expires = time.Now().Add(time.Hour).Unix()
	page, err := a.create(t.Context(), o, cfg.Config.PublicURL)
	check(t, err)
	u, err := url.Parse(page.payURL)
	check(t, err)
	inspect(u.Query())
	qrURL, err := a.(*aliChannel).qrPage(o, cfg.Config.PublicURL)
	check(t, err)
	inspect(qrURL.Query())
	receipt, err := a.query(t.Context(), o.trade)
	check(t, err)
	if receipt == nil || receipt.fen != 121 || receipt.trade != o.trade {
		t.Fatal(receipt)
	}
}
