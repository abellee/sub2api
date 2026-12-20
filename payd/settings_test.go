package main

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAdminSettings(t *testing.T) {
	_, _ = pageChannel(t)
	cfg := channelSettings(t, "alipay")
	exerciseAdminSettings(t, cfg)
}

func exerciseAdminSettings(t *testing.T, cfg settings) {
	cfg.Config.AES = true
	cfg.Secrets["alipay_aes_key"] = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 16)))
	dir := t.TempDir()
	path := filepath.Join(dir, "db")
	token := rand.Text() + rand.Text()
	install := func(name, value string) {
		p := filepath.Join(dir, name)
		check(t, os.WriteFile(p, []byte(value), 0600))
		t.Setenv("PAYD_"+name+"_FILE", p)
	}
	install("ADMIN_TOKEN", token)
	install("CONFIG_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32))))
	t.Setenv("PAYD_PID", "")
	t.Setenv("PAYD_ALIPAY_APP_ID", "")
	db, err := openDB(path, "")
	check(t, err)
	defer func() { db.Close() }()
	m, err := newManager(db, http.DefaultClient)
	check(t, err)
	call := func(method, auth string, body settings) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/internal/config", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+auth)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, req)
		return w
	}
	if call("GET", "", settings{}).Code != 401 || call("PUT", "wrong", cfg).Code != 401 {
		t.Fatal("no management auth")
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, post("/mapi.php", nil))
	if w.Code != 503 {
		t.Fatal("orders accepted without settings")
	}
	if !strings.Contains(call("GET", token, settings{}).Body.String(), `"ready":false`) {
		t.Fatal("initial state")
	}
	w = call("PUT", token, cfg)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var stored []byte
	check(t, db.QueryRow("SELECT encrypted FROM settings").Scan(&stored))
	get := call("GET", token, settings{})
	if !strings.Contains(get.Body.String(), `"alipay_aes_key":true`) {
		t.Fatal("missing configured flag")
	}
	for _, v := range cfg.Secrets {
		if v != "" && (strings.Contains(get.Body.String()+w.Body.String(), v) || bytes.Contains(stored, []byte(v))) {
			t.Fatal("exposed credentials")
		}
	}
	if strings.Contains(get.Body.String(), "PRIVATE KEY") || strings.Contains(get.Body.String(), "secrets") {
		t.Fatal("credentials returned")
	}
	change := settings{Config: cfg.Config, Secrets: map[string]string{"key": "", "alipay_aes_key": "invalid"}}
	change.Config.Minutes = 45
	if w = call("PUT", token, change); w.Code != 400 || !strings.Contains(w.Body.String(), "alipay_aes_key") || m.current.Config.Minutes != 30 {
		t.Fatal("invalid update applied")
	}
	change.Secrets = nil
	if w = call("PUT", token, change); w.Code != 200 || m.current.Config.Minutes != 45 {
		t.Fatal(w.Code, w.Body)
	}
	check(t, db.Close())
	db, err = openDB(path, "")
	check(t, err)
	m, err = newManager(db, http.DefaultClient)
	check(t, err)
	if m.current.Config.Minutes != 45 || m.active.key != cfg.Secrets["key"] {
		t.Fatal("lost settings")
	}
	o, err := m.active.create(t.Context(), sample())
	check(t, err)
	if !strings.Contains(o.payURL, "encrypt_type=AES") {
		t.Fatal("lost AES")
	}
	if cfg.Config.AuthMode == "certificate" {
		if m.current.Secrets["alipay_platform_cert"] != cfg.Secrets["alipay_platform_cert"] || !strings.Contains(o.payURL, "app_cert_sn=") {
			t.Fatal("lost certificates")
		}
		previous := change
		previous.Config.AuthMode = "public_key"
		block, _ := pem.Decode([]byte(cfg.Secrets["alipay_platform_cert"]))
		cert, err := x509.ParseCertificate(block.Bytes)
		check(t, err)
		previous.Secrets = map[string]string{"alipay_public_key": base64.StdEncoding.EncodeToString(cert.RawSubjectPublicKeyInfo)}
		if call("PUT", token, previous).Code != 409 {
			t.Fatal("changed mode with pending payment")
		}
	}
	change.Config.NotifyURL = "https://other.example.com/notify"
	if call("PUT", token, change).Code != 409 {
		t.Fatal("rerouted pending payment")
	}
	check(t, m.active.settle(t.Context(), "alipay", &receipt{o.trade, "txn", 121}))
	if call("PUT", token, change).Code != 409 {
		t.Fatal("rerouted undelivered notification")
	}
	change.Config.NotifyURL = cfg.Config.NotifyURL
	change.Config.PID = "2002"
	if call("PUT", token, change).Code != 409 {
		t.Fatal("changed merchant")
	}
	change.Config.PID = cfg.Config.PID
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if call("GET", token, settings{}).Code != 200 || call("PUT", token, change).Code != 200 {
				t.Error("concurrent read/update")
			}
		})
	}
	wg.Wait()
	install("CONFIG_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))))
	if _, err = newManager(db, http.DefaultClient); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestEnvironmentOnly(t *testing.T) {
	_, _ = pageChannel(t)
	cfg := channelSettings(t, "alipay")
	t.Setenv("PAYD_ADMIN_TOKEN_FILE", "")
	t.Setenv("PAYD_CONFIG_KEY_FILE", "")
	db, err := openDB(filepath.Join(t.TempDir(), "db"), "")
	check(t, err)
	defer db.Close()
	m, err := newManager(db, http.DefaultClient)
	check(t, err)
	if m.active.pid != cfg.Config.PID {
		t.Fatal("environment settings not loaded")
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/internal/config", nil))
	if w.Code != 404 {
		t.Fatal("management interface exposed")
	}
}
