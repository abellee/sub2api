package schedulerd

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"time"

	s "github.com/Wei-Shaw/sub2api/internal/scheduling"
)

func Handler(token, version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": version})
	})
	mux.HandleFunc("POST /v1/plan", func(w http.ResponseWriter, r *http.Request) {
		if len(token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req s.Request
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, s.MaxBytes))
		d.DisallowUnknownFields()
		now := time.Now().Unix()
		if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.Version != s.Version || req.Through > now || now-req.Through >= s.Lifetime {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(Build(req))
	})
	return mux
}
