package relay

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mediad/internal/config"
)

func TestRemoteFilesRouteAfterRestartWithoutSavingMedia(t *testing.T) {
	var gets atomic.Int32
	var expired atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer upstream-secret" || r.Header.Get("Cookie") != "" {
			t.Error("wrong upstream credentials")
		}
		if expired.Load() {
			w.Header().Set("Location", "https://private.invalid/?secret=hidden")
			w.Header().Set("Set-Cookie", "private=hidden")
			w.WriteHeader(410)
			io.WriteString(w, "private upstream error")
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		if r.Method == "GET" {
			gets.Add(1)
		}
		http.ServeContent(w, r, "movie.mp4", time.Time{}, strings.NewReader(strings.TrimPrefix(r.URL.Path, "/")))
	}))
	defer up.Close()
	root := t.TempDir()
	state, media := filepath.Join(root, "tasks"), filepath.Join(root, "media")
	store, err := NewDiskStore(state)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	task := &Task{ID: "mtask_remote", UserID: "2", KeyID: "7", UpstreamURL: up.URL, Credential: "upstream-secret", Schema: testSchema(), Status: StatusSucceeded, CallbackState: CallbackPending, CreatedAt: old, CompletedAt: &old, Result: map[string]any{"files": []any{up.URL + "/first?private=token", up.URL + "/second?private=token"}}}
	task.Schema.Request.Credential = map[string]string{"Authorization": "Bearer {credential}"}
	tracker := NewTracker(store, nil, nil, nil)
	defer tracker.Stop()
	tracker.ConfigureFiles(media, 1024)
	tracker.ConfigureDownloads("https://media.example")
	task.Files, err = tracker.stager.Stage(t.Context(), task)
	if err != nil || len(task.Files) != 2 || gets.Load() != 0 {
		t.Fatal("generation downloaded file bodies", err, gets.Load())
	}
	if files, err := tracker.stager.Stage(t.Context(), task); err != nil || len(files) != 2 || gets.Load() != 0 {
		t.Fatal("mapping retry downloaded media", err)
	}
	if err = store.Create(task); err != nil {
		t.Fatal(err)
	}
	if err = tracker.prepareDownloadLinks(task); err != nil {
		t.Fatal(err)
	}
	for _, file := range task.Files {
		if !file.Remote || file.SHA256 != "" || file.ContentType != "video/mp4" {
			t.Fatal("fabricated local file metadata", file)
		}
		data, err := os.ReadFile(filepath.Join(media, task.ID, file.ID+".remote"))
		var mapping remoteFile
		if err != nil || json.Unmarshal(data, &mapping) != nil || mapping.URL == "" {
			t.Fatal("mapping not persisted", err)
		}
		if _, err := os.Stat(filepath.Join(media, task.ID, file.ID)); !os.IsNotExist(err) {
			t.Fatal("private mapping could be served by an older server")
		}
	}
	callback, _ := BuildCallbackPayload(task)
	if bytes.Contains(callback, []byte(up.URL)) || bytes.Contains(callback, []byte("upstream-secret")) {
		t.Fatal("private mapping leaked in callback")
	}
	newMux := func(s *MemoryStore) (*http.ServeMux, *Tracker) {
		tr := NewTracker(s, nil, nil, nil)
		t.Cleanup(tr.Stop)
		tr.ConfigureFiles(media, 1024)
		mux := http.NewServeMux()
		NewRelayHandler(nil, s, tr, relaySecret, nil).Register(mux)
		NewManagementHandler(nil, s, tr, "admin").Register(mux)
		return mux, tr
	}
	mux, _ := newMux(store)
	uri := func(i int) string { u, _ := url.Parse(task.Files[i].DownloadURL); return u.RequestURI() }
	request := func(mux *http.ServeMux, method, uri string, headers http.Header) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, uri, nil)
		if headers != nil {
			r.Header = headers
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := request(mux, "GET", uri(0), nil); w.Code != 404 || gets.Load() != 0 {
		t.Fatal("unsettled proxy exposed", w.Code)
	}
	task.CallbackState = CallbackConfirmed
	if err = store.Update(task); err != nil {
		t.Fatal(err)
	}
	// Mappings follow the provider, even after local retention and disk cleanup.
	if n, err := store.GCFiles(1, media); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := store.gcImagesForDisk(85, media, func(string) (float64, error) { return 99, nil }); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	restarted, err := NewDiskStore(state)
	if err != nil {
		t.Fatal(err)
	}
	mux, tr := newMux(restarted)
	for i, want := range []string{"first", "second"} {
		w := request(mux, "GET", uri(i), http.Header{"Cookie": {"user=private"}, "Authorization": {"Bearer client-secret"}})
		if w.Code != 200 || w.Body.String() != want {
			t.Fatal("wrong upstream file", w.Code, w.Body.String())
		}
	}
	if w := request(mux, "HEAD", uri(0), nil); w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "5" {
		t.Fatal("HEAD failed", w.Code, w.Header())
	}
	if w := request(mux, "GET", uri(0), http.Header{"Range": {"bytes=1-3"}}); w.Code != 206 || w.Body.String() != "irs" || w.Header().Get("Content-Range") != "bytes 1-3/5" {
		t.Fatal("video range failed", w.Code, w.Body.String())
	}
	if w := request(mux, "GET", uri(0), http.Header{"Range": {"bytes=100-200"}}); w.Code != 416 || w.Body.Len() != 0 {
		t.Fatal("invalid range", w.Code)
	}
	if w := request(mux, "GET", strings.Replace(uri(0), "f0000", "f0001", 1), nil); w.Code != 404 {
		t.Fatal("file token reused")
	}
	for _, format := range []string{"openai_b64_json", "openai_sse", "openai_edit_sse"} {
		r := signedRequest(t, "GET", "/relay/tasks/"+task.ID+"?response_format="+format, nil, map[string]string{HeaderUserID: "2"})
		w := httptest.NewRecorder()
		NewRelayHandler(nil, restarted, tr, relaySecret, nil).handleStandardResult(w, r, task, format)
		if w.Code != 200 || !strings.Contains(w.Body.String(), base64.StdEncoding.EncodeToString([]byte("first"))) {
			t.Fatal("base64 compatibility", format, w.Code, w.Body.String())
		}
	}
	management := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(fmt.Sprintf(`{"user_id":2,"files":[{"task_id":%q,"file_id":"f0000"}]}`, task.ID)))
		r.Header.Set("Authorization", "Bearer admin")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := management("/management/files/status"); w.Code != 200 || !strings.Contains(w.Body.String(), `"available":true`) || !strings.Contains(w.Body.String(), `"remote":true`) || strings.Contains(w.Body.String(), "expires_at") {
		t.Fatal("library proxy hidden", w.Body.String())
	}
	expired.Store(true)
	if w := request(mux, "GET", uri(0), nil); w.Code != 410 || strings.Contains(w.Body.String(), "private") || w.Header().Get("Location") != "" || w.Header().Get("Set-Cookie") != "" {
		t.Fatal("expiry leaked upstream error", w.Code, w.Body.String(), w.Header())
	}
	restarted.mu.Lock()
	protected := restarted.fileDownloadProtected(task.ID, "f0000")
	restarted.mu.Unlock()
	if !protected {
		t.Fatal("proxy retry grace missing")
	}
	if err := restarted.deleteResultFile(task.ID, "f0000", "2", media); err != nil {
		t.Fatal("manual mapping deletion blocked by completed preview", err)
	}
	// Retry grace is process-local; the deletion itself persists across restarts.
	restarted, err = NewDiskStore(state)
	if err != nil {
		t.Fatal(err)
	}
	mux, _ = newMux(restarted)
	if w := management("/management/files/delete"); w.Code != 200 || !strings.Contains(w.Body.String(), `"deleted":true`) {
		t.Fatal("mapping deletion failed", w.Body.String())
	}
	if w := request(mux, "GET", uri(0), nil); w.Code != 404 {
		t.Fatal("deleted mapping accessible", w.Code)
	}
	if _, err := os.Stat(filepath.Join(media, task.ID, "f0000.remote")); !os.IsNotExist(err) {
		t.Fatal("private mapping retained after deletion", err)
	}
}

func TestRemoteMetadataFallbackAndCredentialRedirects(t *testing.T) {
	var getBytes atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credential leaked to CDN")
		}
		if r.Method == "HEAD" {
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("Range") != "bytes=0-511" && r.Header.Get("Range") != "bytes=0-0" {
			t.Error("missing bounded metadata probe")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Range", "bytes 0-511/1024")
		w.WriteHeader(206)
		n, _ := w.Write(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 504)...))
		getBytes.Add(int32(n))
	}))
	defer cdn.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			t.Error("missing same-origin credential")
		}
		http.Redirect(w, r, cdn.URL+"/image", 302)
	}))
	defer origin.Close()
	schema := testSchema()
	schema.Request.Credential = map[string]string{"X-Api-Key": "{credential}"}
	s := &ResultStager{Root: t.TempDir(), MaxBytes: 2048}
	task := &Task{ID: "mtask_redirect", UpstreamURL: origin.URL, Credential: "secret", Schema: schema}
	file, err := s.save(t.Context(), task, "f0000", "/image")
	if err != nil || !file.Remote || file.Size != 1024 || file.ContentType != "image/png" || getBytes.Load() != 512 {
		t.Fatal(file, err, getBytes.Load())
	}
	s.MaxBytes = 512
	if _, err := s.save(t.Context(), task, "f0001", "/image"); err == nil {
		t.Fatal("oversized upstream file accepted")
	}
	// Third-party result URLs must never receive the origin's credential.
	s.MaxBytes = 2048
	if _, err := s.save(t.Context(), task, "f0002", cdn.URL+"/image"); err != nil {
		t.Fatal(err)
	}
	mapping, err := os.Open(filepath.Join(s.Root, task.ID, "f0000.remote"))
	if err != nil {
		t.Fatal(err)
	}
	defer mapping.Close()
	tracker := NewTracker(NewMemoryStore(nil), nil, nil, nil)
	defer tracker.Stop()
	tracker.ConfigureFiles(s.Root, 2048)
	w := httptest.NewRecorder()
	NewRelayHandler(nil, tracker.store, tracker, relaySecret, nil).serveRemoteFile(w, httptest.NewRequest("HEAD", "/", nil), task, file, mapping, true)
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "1024" {
		t.Fatal("HEAD fallback failed", w.Code, w.Header())
	}
}

func TestRemoteUnknownSizeAndClientCancellation(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.(http.Flusher).Flush() // Deliberately omit Content-Length.
		if r.Method != "HEAD" {
			_, _ = io.WriteString(w, "image")
		}
	}))
	defer up.Close()
	s := &ResultStager{Root: t.TempDir(), MaxBytes: 1024}
	task := &Task{ID: "mtask_unknown_size", UpstreamURL: up.URL}
	file, err := s.save(t.Context(), task, "f0000", up.URL+"/image")
	if err != nil || !file.Remote || file.Size != 0 {
		t.Fatal("unknown size not preserved", file, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if resp, err := s.requestRemote(ctx, remoteFile{URL: up.URL}, "GET", nil); err == nil {
		resp.Body.Close()
		t.Fatal("cancelled client still fetched file")
	}
}

func TestMixedRemoteAndInlineRetention(t *testing.T) {
	store := NewMemoryStore(nil)
	root := t.TempDir()
	old := time.Now().Add(-time.Hour)
	task := &Task{ID: "mtask_mixed", UserID: "2", Status: StatusSucceeded, CallbackState: CallbackConfirmed, CreatedAt: old, CompletedAt: &old, Files: []ResultFile{{ID: "f0000", Remote: true, ContentType: "image/png"}, {ID: "f0001", ContentType: "image/png"}}}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	for _, file := range task.Files {
		name := file.ID
		if file.Remote {
			name += ".remote"
		}
		if err := WriteState(filepath.Join(root, task.ID, name), remoteFile{URL: "https://upstream.example/image"}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := store.GCFiles(1, root); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	saved, _ := store.Get(task.ID)
	if len(saved.Files) != 1 || !saved.Files[0].Remote || saved.FilesAcknowledged || saved.FilesDeletedAt != nil {
		t.Fatal("remote file expired locally", saved)
	}
	if n, err := store.gcImagesForDisk(85, root, func(string) (float64, error) { return 99, nil }); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(filepath.Join(root, task.ID, "f0000.remote")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, task.ID, "f0001")); !os.IsNotExist(err) {
		t.Fatal("inline file retained", err)
	}
	// Library status must not advertise the local retention time for remote files.
	tracker := NewTracker(store, nil, nil, nil)
	defer tracker.Stop()
	tracker.ConfigureFiles(root, 1024)
	h := NewManagementHandler(nil, store, tracker, "admin")
	settings, err := config.OpenSettings(filepath.Join(t.TempDir(), "settings.json"), config.Config{PersistCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	h.Settings = settings
	mux := http.NewServeMux()
	h.Register(mux)
	r := httptest.NewRequest("POST", "/management/files/status", strings.NewReader(`{"user_id":2,"files":[{"task_id":"mtask_mixed","file_id":"f0000"}]}`))
	r.Header.Set("Authorization", "Bearer admin")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "expires_at") {
		t.Fatal(w.Body.String())
	}
}
