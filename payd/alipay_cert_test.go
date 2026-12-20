package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"

	"testing"
	"time"
)

func certificateSettings(t *testing.T) (settings, *rsa.PrivateKey) {
	t.Helper()
	app := testKeys(t, "ALIPAY")
	t.Setenv("PAYD_ALIPAY_SELLER_ID", "seller")
	t.Setenv("PAYD_ALIPAY_AUTH_MODE", "certificate")
	t.Setenv("PAYD_ALIPAY_PUBLIC_KEY_FILE", "")
	t.Setenv("PAYD_ALIPAY_AES_KEY_FILE", "")
	ca, err := rsa.GenerateKey(rand.Reader, 2048)
	check(t, err)
	platform, err := rsa.GenerateKey(rand.Reader, 2048)
	check(t, err)
	makeCert := func(serial int64, key *rsa.PrivateKey, parent *x509.Certificate) *x509.Certificate {
		c := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: big.NewInt(serial).String()}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: key == ca}
		if parent == nil {
			parent = c
		}
		der, err := x509.CreateCertificate(rand.Reader, c, parent, &key.PublicKey, ca)
		check(t, err)
		parsed, err := x509.ParseCertificate(der)
		check(t, err)
		return parsed
	}
	root := makeCert(1, ca, nil)
	intermediate := makeCert(2, ca, root)
	for k, v := range map[string]string{"APP_CERT": certPEM(makeCert(3, app, root)), "PLATFORM_CERT": certPEM(makeCert(4, platform, intermediate)) + certPEM(intermediate), "ROOT_CERT": certPEM(root)} {
		path := filepath.Join(t.TempDir(), k+".crt")
		check(t, os.WriteFile(path, []byte(v), 0600))
		t.Setenv("PAYD_ALIPAY_"+k+"_FILE", path)
	}
	return channelSettings(t, "alipay"), platform
}

func TestAlipayCertificateMode(t *testing.T) {
	cfg, key := certificateSettings(t)
	s, _ := testService(t)
	p, err := newAlipay(cfg, &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected certificate lookup")
		return nil, errInvalid
	})})
	check(t, err)
	a := p.(*aliChannel)
	s.channels["alipay"] = a
	in := sample()
	in.returnURL = "https://console.example.com/payment/result?order_id=2"
	o, err := s.create(t.Context(), in)
	check(t, err)
	u, err := url.Parse(o.payURL)
	check(t, err)
	if len(u.Query().Get("app_cert_sn")) != 32 || len(u.Query().Get("alipay_root_cert_sn")) != 32 || len(a.certSN) != 32 {
		t.Fatal("missing certificate serial")
	}
	path := "/return/alipay/" + o.returnID + signedReturn(t, key, o.trade, nil) + "&alipay_cert_sn="
	for _, tc := range []struct {
		sn     string
		status int
	}{{"unknown", 400}, {a.certSN, 303}, {a.certSN, 410}} {
		if got := call(s, httptest.NewRequest("GET", path+tc.sn, nil)).Code; got != tc.status {
			t.Fatal(got)
		}
	}
	v := url.Values{"app_id": {"app"}, "seller_id": {"seller"}, "out_trade_no": {o.trade}, "trade_no": {"txn"}, "trade_status": {"TRADE_SUCCESS"}, "total_amount": {"1.21"}}
	v.Set("sign", signRSA(t, key, v.Encode()))
	v.Set("sign_type", "RSA2")
	for _, tc := range []struct {
		sn     string
		status int
	}{{"other", 400}, {a.certSN, 200}, {"", 200}} {
		if tc.sn == "" {
			v.Del("alipay_cert_sn")
		} else {
			v.Set("alipay_cert_sn", tc.sn)
		}
		if got := call(s, post("/notify/alipay", v)).Code; got != tc.status {
			t.Fatal(got)
		}
	}
	got, err := s.lookup(t.Context(), o.number)
	check(t, err)
	if !got.paid {
		t.Fatal("notification was not applied")
	}
}

func TestAlipayCertificateErrors(t *testing.T) {
	cfg, k := certificateSettings(t)
	for _, name := range []string{"alipay_platform_cert", "alipay_app_cert", "alipay_root_cert"} {
		prev := cfg.Secrets[name]
		cfg.Secrets[name] = "invalid"
		if _, err := newAlipay(cfg, http.DefaultClient); err == nil || err.Error() != name {
			t.Fatal(name, err)
		}
		cfg.Secrets[name] = prev
	}
	block, _ := pem.Decode([]byte(cfg.Secrets["alipay_platform_cert"]))
	cfg.Secrets["alipay_platform_cert"] = string(pem.EncodeToMemory(block))
	if _, err := newAlipay(cfg, http.DefaultClient); err == nil || err.Error() != "alipay_cert_chain" {
		t.Fatal("missing intermediate", err)
	}
	cfg.Secrets["alipay_private_key"] = base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(k))
	if _, err := newAlipay(cfg, http.DefaultClient); err == nil || err.Error() != "alipay_app_cert_key" {
		t.Fatal("wrong private key", err)
	}
	cfg.Config.AuthMode = "other"
	if _, err := newAlipay(cfg, http.DefaultClient); err == nil || err.Error() != "alipay_auth_mode" {
		t.Fatal(err)
	}
}

func TestCertificateSettings(t *testing.T) {
	cfg, _ := certificateSettings(t)
	exerciseAdminSettings(t, cfg)
}
