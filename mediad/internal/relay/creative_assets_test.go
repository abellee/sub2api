package relay

import (
	"bytes"
	"mediad/internal/signature"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCreativeAssetsAndRecovery(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	h := NewRelayHandler(nil, NewMemoryStore(nil), nil, "test", nil)
	RegisterCreativeAssets(mux, h, dir)
	mux.HandleFunc("GET /relay/tasks/{taskID}", h.handleTaskStatus)
	request := func(method, path, secret, group string, data []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		r.Header.Set(HeaderTimestamp, ts)
		r.Header.Set(HeaderSignature, signature.Sign(secret, ts, method, path, data))
		r.Header.Set(HeaderUserID, "2")
		r.Header.Set(HeaderGroupID, group)
		r.Header.Set(HeaderKeyID, "2")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const id = "up-aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const path = "/creative-assets/" + id
	for _, want := range []int{201, 409} {
		if w := request("PUT", path, "test", "", []byte("data")); w.Code != want {
			t.Fatal(w.Code)
		}
	}
	if w := request("GET", path, "invalid", "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request("GET", path, "test", "", nil); w.Body.String() != "data" {
		t.Fatal(w.Body.String())
	}
	file := filepath.Join(dir, "creative-assets", id)
	old := time.Now().Add(-31 * time.Minute)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	if w := request("GET", path, "test", "", nil); w.Code != 410 {
		t.Fatal(w.Code)
	}
	ExpireCreativeAssets(dir)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	digest := strings.Repeat("b", 64)
	if err := h.store.Create(&Task{ID: "mtask_original", UserID: "2", KeyID: "2", GroupID: "4", IdempotencyKey: digest, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	lookup := "/relay/tasks/lookup-" + digest
	if w := request("GET", lookup, "test", "5", nil); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := request("GET", lookup, "test", "4", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "mtask_original") {
		t.Fatal(w.Body.String())
	}
}
