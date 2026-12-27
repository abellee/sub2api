package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type MediaCallbacks struct {
	db      *sql.DB
	secrets SecretEncryptor
	client  *http.Client
}

type MediaCallbackConfig struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

func NewMediaCallbacks(db *sql.DB, secrets SecretEncryptor) *MediaCallbacks {
	client := newSSRFSafeHTTPClient(6 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &MediaCallbacks{db: db, secrets: secrets, client: client}
}

func callbackBinding(userID int64) string {
	return fmt.Sprintf("media-callback:v1:%d:", userID)
}

// Do not send queued events to a newly configured destination.
func (s *MediaCallbacks) Load(ctx context.Context, userID int64, at time.Time) (MediaCallbackConfig, error) {
	var cfg MediaCallbackConfig
	var ciphertext string
	var updated time.Time
	err := s.db.QueryRowContext(ctx, "SELECT ciphertext,updated_at FROM media_callbacks WHERE user_id=$1", userID).Scan(&ciphertext, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if !at.IsZero() && updated.After(at) {
		return cfg, nil
	}
	plain, err := s.secrets.Decrypt(ciphertext)
	if err != nil {
		return cfg, err
	}
	raw, ok := strings.CutPrefix(plain, callbackBinding(userID))
	if !ok {
		return cfg, errors.New("invalid callback owner")
	}
	err = json.Unmarshal([]byte(raw), &cfg)
	return cfg, err
}

func (s *MediaCallbacks) Save(ctx context.Context, userID int64, cfg MediaCallbackConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	ciphertext, err := s.secrets.Encrypt(callbackBinding(userID) + string(raw))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO media_callbacks (user_id,ciphertext) VALUES ($1,$2)
 ON CONFLICT(user_id) DO UPDATE SET ciphertext=EXCLUDED.ciphertext,updated_at=NOW()`, userID, ciphertext)
	return err
}

func (s *MediaCallbacks) Delete(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM media_callbacks WHERE user_id=$1", userID)
	return err
}

func ValidMediaCallbackURL(ctx context.Context, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Hostname(), "%") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	ctx, cancel := context.WithTimeout(ctx, monitorEndpointResolveTimeout)
	defer cancel()
	blocked, err := isPrivateOrLoopbackHost(ctx, u.Hostname())
	return err == nil && !blocked
}

func (s *MediaCallbacks) Post(ctx context.Context, cfg MediaCallbackConfig, payload any) (int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(cfg.Secret))
	_, _ = mac.Write([]byte(ts + "."))
	_, _ = mac.Write(body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-TokenFree-Timestamp", ts)
	req.Header.Set("X-TokenFree-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	res, err := s.client.Do(req)
	if err != nil {
		return 0, errors.New("callback connection failed")
	}
	res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, errors.New("callback rejected")
	}
	return res.StatusCode, nil
}
