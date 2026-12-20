package relay

import (
	"encoding/json"
	"fmt"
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
	tr        *Tracker
	mux       *http.ServeMux
	schema    *Schema
	base      string
	callbacks chan *Task
	response  atomic.Value
	expired   atomic.Bool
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
		case "GET /v1/videos/original":
			if r.Header.Get("Authorization") != "Bearer provider-private" {
				t.Error("wrong credentials")
			}
			fmt.Fprint(w, f.response.Load())
		case "GET /file":
			if f.expired.Load() {
				w.WriteHeader(410)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			fmt.Fprint(w, "test clip")
		case "POST /callback":
			var event struct {
				ID     string `json:"task_id"`
				Manual bool
				Status string
				Usage  *Usage
				Files  []ResultFile
			}
			if err := json.NewDecoder(r.Body).Decode(&event); err != nil || !event.Manual {
				t.Error("bad callback", err)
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
	f.settle(t, task.ID, "{}", "connection")
	input := fmt.Sprintf(`{"base":%q,"credential":"provider-private","admin_id":2`, f.base)
	for _, tc := range []struct{ body, want string }{
		{`{"status":"failed"}`, "rejected"}, {`{"status":"processing"}`, "pending"}, {`{"id":"other","status":"completed"}`, "mismatch"}, {`{"id":"original","status":"completed","url":"/file"}`, "duration"},
	} {
		f.response.Store(tc.body)
		f.settle(t, task.ID, input+"}", tc.want)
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
	if got.CallbackState != CallbackConfirmed || got.ManualSettlement == nil || got.ManualSettlement.AdminID != 2 || got.ManualSettlement.Seconds != 13 || got.FilesAcknowledged || got.FilesDeletedAt != nil || issueKind(got) != "" || time.Until(got.queryExpires()) < 59*time.Minute {
		t.Fatalf("invalid restored task %+v", got)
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
	if json.Unmarshal([]byte(raw), &page) != nil || page.Total != 1 || !page.Tasks[0].NeedsSeconds || page.Tasks[0].Reason != "textDuration" {
		t.Fatal(raw)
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
