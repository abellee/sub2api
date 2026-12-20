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
func TestAlipay(t *testing.T) {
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
