package main

import (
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
	"strconv"
	"strings"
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
	p, err := newAlipay("app", client)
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
	p, err := newWechat("app", client)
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

func pageChannel(t *testing.T) provider {
	t.Helper()
	testKeys(t, "ALIPAY")
	t.Setenv("PAYD_ALIPAY_MODE", "")
	t.Setenv("PAYD_ALIPAY_SELLER_ID", "seller")
	p, err := newAlipay("app", &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("page creation must only sign the URL locally")
		return nil, errInvalid
	})})
	check(t, err)
	return p
}

func TestAlipayPage(t *testing.T) {
	s, _ := testService(t)
	s.channels["alipay"] = pageChannel(t)
	v := url.Values{"pid": {s.pid}, "sign_type": {"MD5"}, "type": {"alipay"}, "name": {"充值"}, "money": {"1.21"}, "notify_url": {s.notifyURL}, "out_trade_no": {"sub2_test"}}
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
	back := q.Get("return_url")
	if !strings.HasPrefix(back, s.publicURL+"/return/alipay/") {
		t.Fatal(back)
	}
	check(t, s.db.Close())
	s.db, err = openDB(s.database, s.pid)
	check(t, err)
	visit := func(path string) *httptest.ResponseRecorder { return call(s, httptest.NewRequest("GET", path, nil)) }
	w := visit(back + "?out_trade_no=" + o.trade + "&trade_status=TRADE_SUCCESS&return_url=https://other.example.com")
	if w.Code != 303 || w.Header().Get("Location") != dest {
		t.Fatal(w.Code, w.Header())
	}
	after, err := s.lookup(t.Context(), o.number)
	check(t, err)
	if after.paid {
		t.Fatal("browser return credited order")
	}
	_, err = s.db.Exec("UPDATE orders SET expires=0")
	check(t, err)
	if visit(back).Code != 404 || visit(back+"unknown").Code != 404 {
		t.Fatal("invalid return link accepted")
	}
}
