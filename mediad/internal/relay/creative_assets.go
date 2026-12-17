package relay

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var creativeAsset = regexp.MustCompile(`^up-[0-9a-f-]{36}$`)

// Main validates the logged-in owner, grant, expiry, media type and dimensions.
// The signed path is an immutable, single-upload ticket.
func RegisterCreativeAssets(mux *http.ServeMux, h *RelayHandler, dataDir string) {
	dir := filepath.Join(dataDir, "creative-assets")
	handle := func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("asset")
		if !creativeAsset.MatchString(id) || h.relaySecret() == "" {
			http.NotFound(w, r)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
		if err != nil || h.verify(r, data) != nil {
			w.WriteHeader(403)
			return
		}
		path := filepath.Join(dir, id)
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == "GET" {
			f, err := os.Open(path)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil || time.Since(info.ModTime()) > 30*time.Minute {
				w.WriteHeader(410)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = io.Copy(w, f)
			return
		}
		if len(data) == 0 || os.MkdirAll(dir, 0700) != nil {
			w.WriteHeader(400)
			return
		}
		f, err := os.CreateTemp(dir, "upload-")
		if err != nil {
			w.WriteHeader(503)
			return
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			w.WriteHeader(503)
			return
		}
		if os.Link(f.Name(), path) != nil {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(201)
	}
	mux.HandleFunc("PUT /creative-assets/{asset}", handle)
	mux.HandleFunc("GET /creative-assets/{asset}", handle)
}
func ExpireCreativeAssets(dataDir string) {
	if dataDir == "" {
		return
	}
	dir := filepath.Join(dataDir, "creative-assets")
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > 30*time.Minute {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}
