package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaCallbackSignatureAndTest(t *testing.T) {
	ctx := context.Background()
	for _, addr := range []string{"http://example.org", "https://127.0.0.1", "https://[::1]/hook", "https://user@example.org", "https://10.0.0.1", "https://localhost"} {
		require.False(t, ValidMediaCallbackURL(ctx, addr))
	}
	const secret = "unit-secret-for-test"
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-TokenFree-Timestamp")
		mac := hmac.New(sha256.New, []byte(secret))
		fmt.Fprintf(mac, "%s.%s", ts, raw)
		if ts == "" || r.Method != "POST" || r.Header.Get("X-TokenFree-Signature") != fmt.Sprintf("sha256=%x", mac.Sum(nil)) || string(raw) != `{"task_id":"mtask_2"}` {
			t.Error("invalid signed request")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/other", http.StatusFound)
			return
		}
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	s := NewMediaCallbacks(nil, nil)
	cfg := MediaCallbackConfig{URL: receiver.URL, Secret: secret}
	body := map[string]string{"task_id": "mtask_2"}
	_, err := s.Post(ctx, cfg, body)
	require.Error(t, err)
	s.client.Transport = receiver.Client().Transport
	code, err := s.Post(ctx, cfg, body)
	require.NoError(t, err)
	require.Equal(t, 204, code)
	cfg.URL += "/redirect"
	code, err = s.Post(ctx, cfg, body)
	require.Error(t, err)
	require.Equal(t, http.StatusFound, code)
}
