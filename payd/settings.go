package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type publicSettings struct {
	PID       string `json:"pid"`
	PublicURL string `json:"public_url"`
	NotifyURL string `json:"notify_url"`
	Minutes   int    `json:"ttl_minutes"`
	Alipay    bool   `json:"alipay_enabled"`
	Mode      string `json:"alipay_mode"`
	AuthMode  string `json:"alipay_auth_mode"`
	AliApp    string `json:"alipay_app_id"`
	Seller    string `json:"alipay_seller_id"`
	AES       bool   `json:"alipay_aes"`
	Wechat    bool   `json:"wxpay_enabled"`
	WxApp     string `json:"wxpay_app_id"`
	Merchant  string `json:"wxpay_mch_id"`
	Serial    string `json:"wxpay_cert_serial"`
	KeyID     string `json:"wxpay_public_key_id"`
}

type settings struct {
	Config  publicSettings    `json:"config"`
	Secrets map[string]string `json:"secrets"`
}

var secretNames = []string{"key", "alipay_private_key", "alipay_public_key", "alipay_app_cert", "alipay_platform_cert", "alipay_root_cert", "alipay_aes_key", "wxpay_private_key", "wxpay_public_key", "wxpay_api_v3_key"}

func usesAlipayCredential(name, mode string) bool {
	switch name {
	case "alipay_public_key":
		return mode != "certificate"
	case "alipay_app_cert", "alipay_platform_cert", "alipay_root_cert":
		return mode == "certificate"
	}
	return true
}

// Environment-only installations keep working until the first admin save.
func environmentSettings() (settings, error) {
	c := settings{Config: publicSettings{
		PID: env("PID", ""), PublicURL: strings.TrimRight(env("PUBLIC_URL", ""), "/"), NotifyURL: env("NOTIFY_URL", ""),
		Mode: env("ALIPAY_MODE", "page"), AuthMode: env("ALIPAY_AUTH_MODE", "public_key"), AliApp: env("ALIPAY_APP_ID", ""), Seller: env("ALIPAY_SELLER_ID", ""),
		WxApp: env("WXPAY_APP_ID", ""), Merchant: env("WXPAY_MCH_ID", ""), Serial: env("WXPAY_CERT_SERIAL", ""), KeyID: env("WXPAY_PUBLIC_KEY_ID", ""),
	}, Secrets: map[string]string{}}
	ttl, err := time.ParseDuration(env("TTL", "30m"))
	if err != nil || ttl%time.Minute != 0 {
		return c, errors.New("invalid PAYD_TTL, use whole minutes")
	}
	c.Config.Minutes = int(ttl / time.Minute)
	c.Config.Alipay = c.Config.AliApp != ""
	c.Config.Wechat = c.Config.WxApp != ""
	c.Config.AES = env("ALIPAY_AES_KEY_FILE", "") != "" || !c.Config.Alipay
	if c.Config.PID == "" {
		return c, nil
	}
	for _, name := range secretNames {
		if strings.HasPrefix(name, "alipay_") && (!c.Config.Alipay || !usesAlipayCredential(name, c.Config.AuthMode)) || strings.HasPrefix(name, "wxpay_") && !c.Config.Wechat || name == "alipay_aes_key" && !c.Config.AES {
			continue
		}
		value, err := secret(strings.ToUpper(name))
		if err != nil {
			return c, err
		}
		c.Secrets[name] = value
	}
	return c, nil
}

func (m *manager) build(cfg settings) (*service, error) {
	c := cfg.Config
	if !token.MatchString(c.PID) {
		return nil, errors.New("pid")
	}
	if len(cfg.Secrets["key"]) < 32 {
		return nil, errors.New("key")
	}
	for name, value := range map[string]string{"public_url": c.PublicURL, "notify_url": c.NotifyURL} {
		u, err := url.Parse(value)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return nil, errors.New(name)
		}
	}
	if c.Minutes < 1 || c.Minutes > 1440 {
		return nil, errors.New("ttl_minutes")
	}
	channels := map[string]provider{}
	if c.Alipay {
		a, err := newAlipay(cfg, m.client)
		if err != nil {
			return nil, err
		}
		channels["alipay"] = a
	}
	if c.Wechat {
		w, err := newWechat(cfg, m.client)
		if err != nil {
			return nil, err
		}
		channels["wxpay"] = w
	}
	if len(channels) == 0 {
		return nil, errors.New("channels")
	}
	return &service{config: config{pid: c.PID, key: cfg.Secrets["key"], publicURL: c.PublicURL, notifyURL: c.NotifyURL, lifetime: time.Duration(c.Minutes) * time.Minute}, channels: channels, db: m.db, client: m.client}, nil
}

type manager struct {
	db     *sql.DB
	client *http.Client
	token  string
	box    cipher.AEAD
	// Complete requests and worker jobs use the same credentials throughout.
	mu      sync.RWMutex
	current settings
	active  *service
	routes  http.Handler
}

func newManager(db *sql.DB, client *http.Client) (*manager, error) {
	m := &manager{db: db, client: client}
	if env("ADMIN_TOKEN_FILE", "") != "" || env("CONFIG_KEY_FILE", "") != "" {
		token, err := secret("ADMIN_TOKEN")
		if err != nil || len(token) < 32 {
			return nil, errors.New("check PAYD_ADMIN_TOKEN_FILE")
		}
		m.token = token
		key, err := secret("CONFIG_KEY")
		if err != nil {
			return nil, err
		}
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(raw) != 32 || key == token {
			return nil, errors.New("check PAYD_CONFIG_KEY_FILE (32 bytes in Base64, separate from admin token)")
		}
		block, err := aes.NewCipher(raw)
		if err != nil {
			return nil, err
		}
		m.box, err = cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return nil, err
		}
	}
	var encrypted []byte
	err := db.QueryRow("SELECT encrypted FROM settings WHERE id=1").Scan(&encrypted)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		m.current, err = environmentSettings()
		if err != nil {
			return nil, err
		}
		if m.current.Config.PID == "" && m.box != nil {
			var bound string
			err = db.QueryRow("SELECT pid FROM merchant").Scan(&bound)
			if errors.Is(err, sql.ErrNoRows) {
				return m, nil
			}
			return nil, errors.New("existing database requires merchant environment settings for initial import")
		}
	case err != nil:
		return nil, err
	default:
		if m.box == nil {
			return nil, errors.New("stored settings require management keys")
		}
		plain, err := m.box.Open(nil, nil, encrypted, nil)
		if err != nil || json.Unmarshal(plain, &m.current) != nil {
			return nil, errors.New("cannot open payment settings")
		}
	}
	if m.current.Config.AuthMode == "" {
		m.current.Config.AuthMode = "public_key"
	}
	s, err := m.build(m.current)
	if err != nil {
		return nil, err
	}
	if err = bindMerchant(db, s.pid); err != nil {
		return nil, err
	}
	m.active, m.routes = s, s.routes()
	return m, nil
}

func (m *manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/internal/config" && m.box != nil {
		w.Header().Set("Cache-Control", "no-store")
		if !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Bearer "+m.token)) {
			w.WriteHeader(401)
			return
		}
		switch r.Method {
		case http.MethodGet:
			m.mu.RLock()
			defer m.mu.RUnlock()
			m.describe(w)
		case http.MethodPut:
			m.update(w, r)
		default:
			w.WriteHeader(405)
		}
		return
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.active == nil {
		if r.URL.Path == "/health" && r.Method == http.MethodGet && m.db.PingContext(r.Context()) == nil {
			w.Write([]byte("unconfigured"))
			return
		}
		http.Error(w, "payment service not configured", 503)
		return
	}
	m.routes.ServeHTTP(w, r)
}

func (m *manager) describe(w http.ResponseWriter) {
	flags := map[string]bool{}
	for _, name := range secretNames {
		flags[name] = m.current.Secrets[name] != ""
	}
	respond(w, 200, map[string]any{"config": m.current.Config, "configured": flags, "ready": m.active != nil})
}

func (m *manager) update(w http.ResponseWriter, r *http.Request) {
	var next settings
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if d.Decode(&next) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid")
		return
	}
	next.Config.PublicURL = strings.TrimRight(next.Config.PublicURL, "/")
	m.mu.Lock()
	defer m.mu.Unlock()
	if next.Config.AuthMode == "" {
		next.Config.AuthMode = m.current.Config.AuthMode
	}
	input := next.Secrets
	next.Secrets = map[string]string{}
	for _, name := range secretNames {
		if !usesAlipayCredential(name, next.Config.AuthMode) {
			continue
		}
		value := strings.TrimSpace(input[name])
		if value == "" {
			value = m.current.Secrets[name]
		}
		next.Secrets[name] = value
	}
	s, err := m.build(next)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if m.active != nil {
		if s.pid != m.active.pid {
			fail(w, 409, "bound")
			return
		}
		busy, err := m.pending(r.Context(), next)
		if err != nil {
			fail(w, 500, "storage")
			return
		}
		if busy {
			fail(w, 409, "pending")
			return
		}
	}
	if err = m.persist(r.Context(), next); err != nil {
		fail(w, 500, "storage")
		return
	}
	m.current, m.active, m.routes = next, s, s.routes()
	m.describe(w)
}

// Do not switch a merchant, verification key or delivery target mid-payment.
func (m *manager) pending(ctx context.Context, next settings) (bool, error) {
	a, b := m.current.Config, next.Config
	shared := a.NotifyURL != b.NotifyURL || m.current.Secrets["key"] != next.Secrets["key"]
	ali := a.AuthMode != b.AuthMode || a.Alipay != b.Alipay || a.AliApp != b.AliApp || a.Seller != b.Seller || a.AES != b.AES
	wx := a.Wechat != b.Wechat || a.WxApp != b.WxApp || a.Merchant != b.Merchant || a.Serial != b.Serial || a.KeyID != b.KeyID
	for k, v := range next.Secrets {
		if v != m.current.Secrets[k] {
			ali = ali || strings.HasPrefix(k, "alipay_")
			wx = wx || strings.HasPrefix(k, "wxpay_")
		}
	}
	if !shared && !ali && !wx {
		return false, nil
	}
	var busy bool
	err := m.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE (next_check IS NOT NULL OR next_notify IS NOT NULL) AND ((channel='alipay' AND ?) OR (channel='wxpay' AND ?)))`, shared || ali, shared || wx).Scan(&busy)
	return busy, err
}

func (m *manager) persist(ctx context.Context, c settings) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	encrypted := m.box.Seal(nil, nil, data, nil)
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO merchant VALUES(1,?)", c.Config.PID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES(1,?)", encrypted); err != nil {
		return err
	}
	return tx.Commit()
}
