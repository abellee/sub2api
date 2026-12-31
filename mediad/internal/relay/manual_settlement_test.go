package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type manualFixture struct {
	tr           *Tracker
	mux          *http.ServeMux
	schema       *Schema
	base         string
	callbacks    chan *Task
	response     atomic.Value
	expired      atomic.Bool
	failUpload   atomic.Bool
	uploads      atomic.Int32
	reads        atomic.Int32
	queries      atomic.Int32
	failCallback atomic.Bool
}

func newManualFixture(t *testing.T) *manualFixture {
	t.Helper()
	store, err := NewDiskStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := testSchema()
	s.Upstream.Create.Path = "/v1/videos"
	s.Upstream.Query = &CallSpec{Method: "GET", Path: "/v1/videos/{task_id}"}
	s.Response.TaskID = "id"
	s.Response.Status = "status"
	s.Response.Usage = UsageSpec{Unit: UnitSecond, Quantity: "video.duration", FallbackParameter: "duration"}
	s.Response.Result = map[string]string{"video_url": "url"}
	f := &manualFixture{schema: s, mux: http.NewServeMux(), callbacks: make(chan *Task, 10)}
	f.response.Store(`{"id":"original","status":"completed","url":"/file"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/videos/original", "GET /v1/videos/mtask_client_only":
			f.queries.Add(1)
			if r.Header.Get("Authorization") != "Bearer provider-private" {
				t.Error("wrong credentials")
			}
			fmt.Fprint(w, f.response.Load())
		case "GET /file":
			f.reads.Add(1)
			if f.expired.Load() {
				w.WriteHeader(410)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			fmt.Fprint(w, "test clip")
		case "PUT /upload":
			body, _ := io.ReadAll(r.Body)
			if string(body) != "test clip" || r.Header.Get("Authorization") != "" || r.ContentLength != 9 {
				t.Error("wrong object or leaked credentials")
			}
			if f.failUpload.Load() {
				w.WriteHeader(503)
				return
			}
			f.uploads.Add(1)
		case "POST /callback":
			if r.Header.Get("X-Media-Event") == "video.archive" {
				var in struct {
					Action string
					Size   int64
				}
				if json.NewDecoder(r.Body).Decode(&in) != nil || r.Header.Get("X-Media-Signature") == "" {
					t.Error("missing archive signature")
				}
				switch in.Action {
				case "begin":
					if in.Size != 9 {
						t.Error("wrong size")
					}
					fmt.Fprintf(w, `{"part_size":64,"urls":[%q]}`, f.base+"/upload")
				case "complete":
					fmt.Fprint(w, `{"download_url":"https://r2.example/video.mp4"}`)
				case "lookup", "cancel":
					fmt.Fprint(w, "{}")
				default:
					t.Error("unexpected archive request")
				}
				return
			}
			if f.failCallback.Swap(false) {
				w.WriteHeader(500)
				return
			}
			var event struct {
				ID      string `json:"task_id"`
				Manual  bool
				Status  string
				Usage   *Usage
				Files   []ResultFile
				Sources map[string]string `json:"video_sources"`
			}
			if err := json.NewDecoder(r.Body).Decode(&event); err != nil || !event.Manual {
				t.Error("bad callback", err)
			}
			if len(event.Files) > 0 && event.Files[0].Remote && (event.Sources["f0000"] != f.base+"/file" || event.Files[0].DownloadURL != "https://r2.example/video.mp4") {
				t.Error("missing archive link in callback")
			}
			f.callbacks <- &Task{ID: event.ID, Status: event.Status, Usage: event.Usage, Files: event.Files}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(server.Close)
	f.base = server.URL
	f.tr = NewTracker(store, func(id string) (*Schema, bool) { return s, id == s.ID }, server.Client(), nil)
	t.Cleanup(f.tr.Stop)
	f.tr.ConfigureFiles(t.TempDir(), 1<<20)
	f.tr.ConfigureDownloads("https://media.example")
	f.tr.downloadAttempts = 1
	if err := f.tr.SetCallback(CallbackConfig{Enabled: true, URL: server.URL + "/callback", Secret: "private", MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	NewManagementHandler(nil, store, f.tr, "test").Register(f.mux)
	return f
}
func (f *manualFixture) task(id string) *Task {
	old := time.Now().Add(-4 * time.Hour)
	return &Task{ID: id, UserID: "2", KeyID: "2", GroupID: "2", Model: "video-720p", Schema: f.schema, SchemaID: f.schema.ID, SchemaVersion: f.schema.Version, CreatedAt: old, CompletedAt: &old, UpstreamTaskID: "original", UpstreamURL: f.base, Credential: "provider-private", Status: StatusFailed, CallbackState: CallbackConfirmed, FilesAcknowledged: true}
}
func (f *manualFixture) request(t *testing.T, path, body string, code int) string {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req := httptest.NewRequest(method, "/management/tasks/"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	if w.Code != code || strings.Contains(w.Body.String(), "private") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}
func (f *manualFixture) settle(t *testing.T, id, body, want string) {
	t.Helper()
	raw := f.request(t, id+"/settle", body, 200)
	var r struct{ Outcome string }
	if json.Unmarshal([]byte(raw), &r) != nil || r.Outcome != want {
		t.Fatalf("wanted %s, got %s", want, raw)
	}
}
func TestManualLateVideoAfterFailedCallback(t *testing.T) {
	f := newManualFixture(t)
	task := f.task("mtask_expired")
	task.AccountID = 1159
	task.Status = StatusRecoveryRequired
	task.ErrorMessage = "poll_timeout"
	task.Parameters = map[string]any{"duration": 5}
	store := f.tr.store
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	if ids, err := store.ExpireRecovery(time.Now(), f.tr.stager.Root, nil); err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	task, _ = store.Get(task.ID)
	task.CallbackState = CallbackConfirmed
	if err := store.Update(task); err != nil {
		t.Fatal(err)
	}
	if raw := f.request(t, task.ID+"/settle", "{}", 200); !strings.Contains(raw, `"account_id":1159`) || !strings.Contains(raw, `"outcome":"connection"`) {
		t.Fatal(raw)
	}
	input := fmt.Sprintf(`{"base":%q,"credential":"provider-private","admin_id":2`, f.base)
	for _, tc := range []struct{ body, want string }{
		{`{"status":"failed"}`, "rejected"}, {`{"status":"processing"}`, "pending"}, {`{"id":"other","status":"completed"}`, "mismatch"}, {`{"id":"original","status":"completed","video_url":"/file","input":{"video_url":"/reference"}}`, "duration"},
	} {
		f.response.Store(tc.body)
		f.settle(t, task.ID, input+"}", tc.want)
	}
	awaitRecoveryWorkerExit(t, f.tr)
	if f.uploads.Load() != 1 || f.reads.Load() != 1 {
		t.Fatal("video was not archived before duration entry")
	}
	f.expired.Store(true)
	raw := f.request(t, "issues?q=mtask_expired", "", 200)
	if !strings.Contains(raw, "https://r2.example/video.mp4") || !strings.Contains(raw, f.base+"/file") {
		t.Fatal(raw)
	}
	if len(f.callbacks) > 0 {
		t.Fatal("unverified task reached callback")
	}
	f.settle(t, task.ID, input+`,"seconds":13}`, "started")
	awaitRecoveryWorkerExit(t, f.tr)
	f.settle(t, task.ID, "{}", "resolved")
	if len(f.callbacks) != 1 {
		t.Fatal("callback count", len(f.callbacks))
	}
	ev := <-f.callbacks
	if ev.ID != task.ID || ev.Status != StatusSucceeded || ev.Usage == nil || ev.Usage.Quantity != 13 || ev.Usage.Unit != UnitSecond || len(ev.Files) != 1 || ev.Files[0].DownloadURL == "" {
		t.Fatalf("bad settlement %+v", ev)
	}
	restarted, err := NewDiskStore(store.root)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := restarted.Get(task.ID)
	if f.reads.Load() != 1 || f.uploads.Load() != 1 || got.VideoArchives["f0000"].URL != "https://r2.example/video.mp4" {
		t.Fatal("archived result not reused")
	}
	h := NewRelayHandler(nil, f.tr.store, f.tr, "test", nil)
	w := httptest.NewRecorder()
	h.handleStandardResult(w, httptest.NewRequest("GET", "/", nil), got, "grok_video")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "https://r2.example/video.mp4") || strings.Contains(w.Body.String(), f.base) {
		t.Fatal(w.Body.String())
	}
	if got.AccountID != 1159 || got.CallbackState != CallbackConfirmed || got.ManualSettlement == nil || got.ManualSettlement.AdminID != 2 || got.ManualSettlement.Seconds != 13 || got.FilesAcknowledged || got.FilesDeletedAt != nil || issueKind(got) != "" || time.Until(got.queryExpires()) < 59*time.Minute {
		t.Fatalf("invalid restored task %+v", got)
	}
}

func TestIssuesOnlyIncludeVideoGeneration(t *testing.T) {
	f := newManualFixture(t)
	image := testSchema()
	image.ID = "image-rule"
	for _, kind := range []string{"failed", "timeout", "settlement", "retrieval", "unknown"} {
		task := f.task("mtask_image_" + kind)
		task.Schema, task.SchemaID = image, image.ID
		task.InboundEndpoint = "/v1/images/generations/async"
		switch kind {
		case "timeout":
			task.Schema, task.ErrorCode = nil, "recovery_expired"
		case "settlement":
			task.Status, task.CallbackState = StatusSucceeded, CallbackExhausted
			task.Usage = &Usage{Unit: UnitImage, Quantity: 1}
		case "retrieval":
			task.ErrorCode = "result_staging_failed"
		case "unknown":
			task.Status = StatusRecoveryRequired
		}
		if err := f.tr.store.Create(task); err != nil {
			t.Fatal(err)
		}
		f.settle(t, task.ID, "{}", "resolved")
	}
	if f.queries.Load() != 0 || len(f.callbacks) != 0 {
		t.Fatal("image task triggered verification or billing")
	}
	failed := f.task("mtask_h3")
	failed.Model, failed.UpstreamTaskID, failed.ErrorMessage = "H3", "", "no video returned"
	expired := f.task("mtask_expired_route")
	expired.Schema, expired.SchemaID, expired.ErrorCode = nil, "removed", "recovery_expired"
	expired.InboundEndpoint = "/v1/videos/generations"
	legacy := f.task("mtask_expired_rule")
	legacy.Schema, legacy.ErrorCode = nil, "recovery_expired"
	for _, task := range []*Task{failed, expired, legacy} {
		if err := f.tr.store.Create(task); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 3; i++ {
		raw := f.request(t, fmt.Sprintf("issues?q=2&page_size=1&page=%d", i), "", 200)
		var page struct {
			Tasks  []taskIssue
			Counts map[string]int
			Total  int
		}
		if json.Unmarshal([]byte(raw), &page) != nil || page.Total != 3 || len(page.Tasks) != 1 || strings.HasPrefix(page.Tasks[0].ID, "mtask_image_") {
			t.Fatal(raw)
		}
		if len(page.Counts) != 2 || page.Counts["failed"] != 1 || page.Counts["timeout"] != 2 {
			t.Fatal(raw)
		}
	}
	if raw := f.request(t, "issues?q=mtask_image", "", 200); !strings.Contains(raw, `"total":0`) || !strings.Contains(raw, `"counts":{}`) {
		t.Fatal(raw)
	}
	if raw := f.request(t, "issues?kind=failed", "", 200); !strings.Contains(raw, `"reason":"noOutput"`) {
		t.Fatal(raw)
	}
}

func TestManualIssuesAndMissingSeconds(t *testing.T) {
	f := newManualFixture(t)
	store := f.tr.store
	task := f.task("mtask_missing")
	task.Status = StatusSucceeded
	task.FilesAcknowledged = false
	task.Parameters = map[string]any{"duration": "5"}
	task.CallbackState = CallbackExhausted
	task.CallbackAttempts = 10
	task.Files = []ResultFile{{ID: "f0000", Size: 4, ContentType: "video/mp4"}}
	failed := f.task("mtask_failed")
	failed.UpstreamTaskID = ""
	failed.ResponseStatus = 400
	failed.ErrorMessage = "provider-private"
	expired := f.task("mtask_expired")
	expired.ErrorCode = "recovery_expired"
	done := f.task("mtask_done")
	done.Status = StatusSucceeded
	done.FilesDeletedAt = done.CompletedAt
	for _, v := range []*Task{task, failed, expired, done} {
		if err := store.Create(v); err != nil {
			t.Fatal(err)
		}
	}
	var page struct {
		Tasks  []taskIssue
		Counts map[string]int
		Total  int
		Page   int
	}
	raw := f.request(t, "issues?q=2&page_size=1&page=2", "", 200)
	if json.Unmarshal([]byte(raw), &page) != nil || page.Total != 3 || len(page.Tasks) != 1 || page.Page != 2 || page.Counts["failed"] != 1 || page.Counts["timeout"] != 1 || page.Counts["settlement"] != 1 {
		t.Fatal(raw)
	}
	raw = f.request(t, "issues?kind=settlement&q=ORIGINAL", "", 200)
	if json.Unmarshal([]byte(raw), &page) != nil || page.Total != 1 || !page.Tasks[0].NeedsSeconds || page.Tasks[0].Reason != "duration" {
		t.Fatal(raw)
	}
	task.Parameters = map[string]any{"duration": "5s"}
	if reason := NewManagementHandler(nil, store, f.tr, "test").issue(task).Reason; reason != "textDuration" {
		t.Fatal(reason)
	}
	if raw = f.request(t, "issues?q=mtask_failed", "", 200); !strings.Contains(raw, `"reason":"invalid"`) {
		t.Fatal(raw)
	}
	f.settle(t, failed.ID, "{}", "noTask")
	for _, n := range []string{"-1", "0", "1.5", "2147483648"} {
		f.request(t, task.ID+"/settle", `{"seconds":`+n+"}", 400)
	}
	f.settle(t, task.ID, "{}", "duration")
	f.settle(t, task.ID, `{"seconds":13}`, "file")
	dir := filepath.Join(f.tr.stager.Root, task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f0000"), []byte("clip"), 0600); err != nil {
		t.Fatal(err)
	}
	f.tr.active[task.ID] = true
	f.settle(t, task.ID, `{"seconds":13}`, "busy")
	delete(f.tr.active, task.ID)
	f.settle(t, task.ID, `{"seconds":13,"admin_id":2}`, "started")
	awaitRecoveryWorkerExit(t, f.tr)
	if len(f.callbacks) != 1 {
		t.Fatal("wrong callback count")
	}
	ev := <-f.callbacks
	if ev.Usage == nil || ev.Usage.Quantity != 13 {
		t.Fatal(ev)
	}
	if n, err := store.GCFiles(60, f.tr.stager.Root); err != nil || n != 0 {
		t.Fatal("late result removed", err)
	}
}
func TestManualSettlementStopsOnMissingGroupAndKeepsSeconds(t *testing.T) {
	f := newManualFixture(t)
	task := f.task("mtask_moved")
	task.Status, task.CallbackState, task.FilesAcknowledged = StatusSucceeded, CallbackExhausted, false
	task.GroupID = "170"
	task.Files = []ResultFile{{ID: "f0000", Size: 4, ContentType: "video/mp4"}}
	dir := filepath.Join(f.tr.stager.Root, task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f0000"), []byte("clip"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.tr.store.Create(task); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event struct {
			Group  string `json:"group_id"`
			Usage  Usage
			Manual bool
		}
		if json.NewDecoder(r.Body).Decode(&event) != nil || event.Group != "170" || !event.Manual || event.Usage.Quantity != 16 {
			t.Error("manual callback lost billing details")
		}
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(422)
			fmt.Fprint(w, `{"reason":"originalGroup"}`)
		case 2:
			w.WriteHeader(500)
			fmt.Fprint(w, `{"reason":"billing"}`)
		}
	}))
	defer server.Close()
	if err := f.tr.SetCallback(CallbackConfig{Enabled: true, URL: server.URL, Secret: "test", MaxAttempts: 2, BackoffBase: 1}); err != nil {
		t.Fatal(err)
	}
	f.settle(t, task.ID, `{"admin_id":2,"seconds":16}`, "started")
	awaitRecoveryWorkerExit(t, f.tr)
	saved, _ := f.tr.store.Get(task.ID)
	if calls.Load() != 1 || saved.CallbackState != CallbackExhausted || saved.LastCallbackError != "settlement:originalGroup" {
		t.Fatal("permanent rejection should stop immediately")
	}
	f.settle(t, task.ID, `{"admin_id":2}`, "started")
	awaitRecoveryWorkerExit(t, f.tr)
	saved, _ = f.tr.store.Get(task.ID)
	if calls.Load() != 3 || saved.CallbackState != CallbackConfirmed || saved.ManualSettlement.Seconds != 16 || f.queries.Load() != 0 {
		t.Fatal("temporary failure should retry with the saved seconds and original result")
	}
}

func TestManualVideoArchivalRetry(t *testing.T) {
	f := newManualFixture(t)
	task := f.task("mtask_retry")
	task.Status = StatusSucceeded
	task.FilesAcknowledged = false
	task.CallbackState = CallbackExhausted
	task.CallbackAttempts = 10
	task.Files = []ResultFile{{ID: "f0000", Remote: true, ContentType: "video/mp4"}}
	dir := filepath.Join(f.tr.stager.Root, task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := WriteState(filepath.Join(dir, "f0000.remote"), remoteFile{URL: f.base + "/file"}); err != nil {
		t.Fatal(err)
	}
	if err := f.tr.store.Create(task); err != nil {
		t.Fatal(err)
	}
	f.failUpload.Store(true)
	f.tr.RetryVideoArchives()
	awaitRecoveryWorkerExit(t, f.tr)
	saved, _ := f.tr.store.Get(task.ID)
	if saved.ArchiveError != "r2Failed" || len(f.callbacks) > 0 {
		t.Fatal("archive outage did not block delivery")
	}
	f.expired.Store(true)
	f.failUpload.Store(false)
	f.tr.now = func() time.Time { return time.Now().Add(6 * time.Minute) }
	f.tr.RetryVideoArchives()
	awaitRecoveryWorkerExit(t, f.tr)
	saved, _ = f.tr.store.Get(task.ID)
	if f.uploads.Load() != 1 || f.reads.Load() != 1 || saved.ArchiveError != "" || saved.VideoArchives["f0000"].URL == "" || len(f.callbacks) > 0 {
		t.Fatal("retry must use the temporary file and never bill")
	}
	if _, err := os.Stat(f.tr.videoCachePath(task.ID, "f0000")); !os.IsNotExist(err) {
		t.Fatal("temporary file retained")
	}
	h := NewRelayHandler(nil, f.tr.store, f.tr, "test", nil)
	out := h.publicResult(saved, map[string]any{"url": saved.VideoArchives["f0000"].URL}).(map[string]any)
	if out["url"] != "" {
		t.Fatal("unpaid video exposed")
	}
	f.settle(t, task.ID, `{"seconds":13}`, "started")
	awaitRecoveryWorkerExit(t, f.tr)
	if len(f.callbacks) != 1 || f.uploads.Load() != 1 {
		t.Fatal("incorrect charge or upload count")
	}
}

func TestVideoArchivedOnFirstBillingFailure(t *testing.T) {
	f := newManualFixture(t)
	task := f.task("mtask_billing")
	task.Status = StatusSucceeded
	task.FilesAcknowledged = false
	task.CallbackState = CallbackPending
	task.Usage = &Usage{Unit: UnitSecond, Quantity: 12}
	task.Files = []ResultFile{{ID: "f0000", Remote: true, ContentType: "video/mp4"}}
	dir := filepath.Join(f.tr.stager.Root, task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := WriteState(filepath.Join(dir, "f0000.remote"), remoteFile{URL: f.base + "/file"}); err != nil {
		t.Fatal(err)
	}
	if err := f.tr.store.Create(task); err != nil {
		t.Fatal(err)
	}
	f.failCallback.Store(true)
	f.tr.deliver(task)
	if f.uploads.Load() != 1 || task.CallbackState != CallbackExhausted || len(f.callbacks) != 0 {
		t.Fatal("unacknowledged video was not saved")
	}
	f.expired.Store(true)
	f.settle(t, task.ID, "{}", "started")
	awaitRecoveryWorkerExit(t, f.tr)
	if f.uploads.Load() != 1 || len(f.callbacks) != 1 {
		t.Fatal("archived result was not used")
	}
}

func TestArchivedVideoProxyRenewsSignedLink(t *testing.T) {
	f := newManualFixture(t)
	var refreshed, downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/renew":
			refreshed.Add(1)
			fmt.Fprintf(w, `{"download_url":"http://%s/file?X-Amz-Signature=fresh"}`, r.Host)
		case "/file":
			if r.Method != "GET" || r.Header.Get("Range") != "bytes=0-0" || r.URL.Query().Get("X-Amz-Signature") != "fresh" {
				t.Error("did not use refreshed GET signature")
			}
			downloads.Add(1)
			w.Header().Set("Content-Range", "bytes 0-0/9")
			w.WriteHeader(206)
			fmt.Fprint(w, "t")
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	if err := f.tr.SetCallback(CallbackConfig{Enabled: true, URL: server.URL + "/renew", Secret: "private"}); err != nil {
		t.Fatal(err)
	}
	task := f.task("mtask_proxy")
	task.Status, task.FilesAcknowledged = StatusSucceeded, false
	task.VideoArchives = map[string]videoArchive{"f0000": {URL: "https://r2.example/?X-Amz-Signature=expired", Updated: time.Now().Add(-8 * 24 * time.Hour)}}
	h := NewRelayHandler(nil, f.tr.store, f.tr, "test", nil)
	w := httptest.NewRecorder()
	h.serveRemoteFile(w, httptest.NewRequest("HEAD", "/", nil), task, ResultFile{ID: "f0000", Remote: true}, nil, true)
	if w.Code != 200 || w.Header().Get("Content-Length") != "9" || refreshed.Load() != 1 || downloads.Load() != 1 {
		t.Fatal("private video unavailable", w.Code, w.Header())
	}
}

func TestVideoArchiveDownloadModes(t *testing.T) {
	for _, code := range []int{401, 403, 416} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			var full atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodHead {
					w.WriteHeader(405)
				} else if r.Header.Get("Range") != "" {
					w.WriteHeader(code)
				} else {
					full.Add(1)
					w.Header().Set("Content-Type", "video/mp4")
					fmt.Fprint(w, "test clip")
				}
			}))
			defer server.Close()
			f := newManualFixture(t)
			task := f.task("mtask_range")
			task.Usage = &Usage{Unit: UnitSecond, Quantity: 3}
			_, err := f.tr.stager.saveRemote(context.Background(), task, "f0000", server.URL)
			if task.VideoArchives["f0000"].Source != server.URL {
				t.Fatal("source not recorded")
			}
			if code == 416 {
				if err != nil || full.Load() != 1 {
					t.Fatal("missing complete download", err)
				}
			} else if err == nil || full.Load() != 0 {
				t.Fatal("retried a rejected request")
			}
		})
	}
}

func TestManualExpiredLinkDoesNotBill(t *testing.T) {
	f := newManualFixture(t)
	task := f.task("mtask_link")
	f.expired.Store(true)
	f.response.Store(`{"id":"original","status":"completed","video":{"duration":7},"url":"/file"}`)
	if err := f.tr.store.Create(task); err != nil {
		t.Fatal(err)
	}
	f.settle(t, task.ID, `{"seconds":12}`, "unexpectedSeconds")
	f.settle(t, task.ID, "{}", "started")
	awaitRecoveryWorkerExit(t, f.tr)
	got, _ := f.tr.store.Get(task.ID)
	if issueKind(got) != "retrieval" || got.Usage != nil {
		t.Fatal(got)
	}
	for len(f.callbacks) > 0 {
		if ev := <-f.callbacks; ev.Status != StatusFailed || ev.Usage != nil {
			t.Fatal(ev)
		}
	}
}

func TestManualLookupWithOnlyClientIDRequiresEcho(t *testing.T) {
	f := newManualFixture(t)
	task := f.task("mtask_client_only")
	task.QueryByTaskID = true
	task.UpstreamTaskID, task.Credential, task.UpstreamURL = "", "", ""
	task.ErrorCode = "recovery_expired"
	if err := f.tr.store.Create(task); err != nil {
		t.Fatal(err)
	}
	input := fmt.Sprintf(`{"base":%q,"credential":"provider-private","admin_id":2}`, f.base)
	f.response.Store(`{"submission_status":"submit_unknown"}`)
	f.settle(t, task.ID, input, "pending")
	f.response.Store(`{"id":"other","status":"completed","url":"/file"}`)
	f.settle(t, task.ID, input, "mismatch")
	if f.reads.Load() != 0 || len(f.callbacks) != 0 {
		t.Fatal("unverified video was processed")
	}
	f.response.Store(`{"client_task_id":"mtask_client_only","id":"original","status":"completed","url":"/file","video":{"duration":5}}`)
	f.settle(t, task.ID, input, "started")
	awaitRecoveryWorkerExit(t, f.tr)
	got, _ := f.tr.store.Get(task.ID)
	if got.UpstreamTaskID != "original" || got.Status != StatusSucceeded || len(f.callbacks) != 1 {
		t.Fatal(got.UpstreamTaskID, got.Status, len(f.callbacks))
	}
}
