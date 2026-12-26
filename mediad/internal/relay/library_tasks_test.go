package relay

import (
	"context"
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

func TestVideoProgressWhilePolling(t *testing.T) {
	for _, lookup := range []bool{false, true} {
		t.Run(fmt.Sprint(lookup), func(t *testing.T) {
			var requests atomic.Int32
			finish := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if requests.Add(1) == 1 {
					fmt.Fprint(w, `{"status":"processing","progress":"42.5%"}`)
					return
				}
				select {
				case <-finish:
					fmt.Fprint(w, `{"status":"failed","progress":49}`)
				case <-r.Context().Done():
				}
			}))
			defer up.Close()
			store := NewMemoryStore(nil)
			tracker := NewTracker(store, nil, up.Client(), nil)
			tracker.interval = time.Millisecond
			defer tracker.Stop()
			schema := &Schema{Upstream: UpstreamSpec{Query: &CallSpec{Path: "/videos/{task_id}"}}, Response: ResponseSpec{Status: "status", Usage: UsageSpec{Unit: UnitSecond}}, TaskStates: TaskStatesSpec{Failure: []string{"failed"}}}
			task := &Task{ID: "mtask_live", UserID: "2", Status: StatusProcessing, CreatedAt: time.Now(), Schema: schema, UpstreamURL: up.URL, UpstreamTaskID: "provider", QueryByTaskID: lookup}
			if err := store.Create(task); err != nil {
				t.Fatal(err)
			}
			tracker.Track(task)
			current := awaitTask(t, store, task.ID, func(v *Task) bool { return v.Progress != nil })
			h := NewRelayHandler(nil, store, tracker, relaySecret, nil)
			w := httptest.NewRecorder()
			h.handleStandardResult(w, httptest.NewRequest("GET", "/", nil), current, "grok_video")
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"progress":42.5`) || !strings.Contains(w.Body.String(), `"status":"pending"`) {
				t.Fatal(w.Body.String())
			}
			public, _ := store.PublicTask(task.ID)
			if *publicTaskView(public)["progress"].(*float64) != 42.5 {
				t.Fatal("public status lost progress")
			}
			close(finish)
			failed := awaitTask(t, store, task.ID, func(v *Task) bool { return v.Status == StatusFailed })
			if failed.CompletedAt == nil || *failed.Progress != 49 {
				t.Fatal("missing final progress or timestamp")
			}
			w = httptest.NewRecorder()
			h.handleStandardResult(w, httptest.NewRequest("GET", "/", nil), failed, "grok_video")
			if w.Header().Get("X-Media-Task-Progress") != "49" || w.Header().Get("X-Media-Task-Status") != "failed" {
				t.Fatal(w.Header())
			}
		})
	}
}

func TestVideoProgressSamples(t *testing.T) {
	task := &Task{}
	schema := &Schema{Response: ResponseSpec{Status: "results.0.status"}}
	for _, sample := range []string{"0", "null", "-1", "101", `"NaN"`, `"text"`} {
		if _, err := extractQuery(schema, []byte(`{"results":[{"status":"running","progress":`+sample+`}]}`), task); err != nil || task.Progress == nil || *task.Progress != 0 {
			t.Fatal(sample, err)
		}
	}
	task.Status = StatusSucceeded
	if *task.progress() != 100 {
		t.Fatal("success must be complete")
	}
}

func TestLibraryCreationWatch(t *testing.T) {
	store := NewMemoryStore(nil)
	tracker := NewTracker(store, nil, nil, nil)
	defer tracker.Stop()
	tracker.ConfigureFiles(t.TempDir(), 1024)
	h := NewManagementHandler(nil, store, tracker, "management")
	type page struct {
		Tasks  []libraryTask `json:"tasks"`
		Cursor string        `json:"watch_cursor"`
	}
	query := func(body string) page {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/management/library/tasks", strings.NewReader(body))
		h.handleLibraryTasks(w, r)
		var p page
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return p
	}
	initial := query(`{"user_id":2}`)
	if initial.Cursor == "" || len(initial.Tasks) != 0 {
		t.Fatal(initial)
	}
	changed := store.libraries["2"].changed
	create := func(id, owner, endpoint string) *Task {
		task := &Task{ID: id, UserID: owner, InboundEndpoint: endpoint, CreatedAt: time.Now(), Status: StatusQueued}
		if err := store.Create(task); err != nil {
			t.Fatal(err)
		}
		return task
	}
	create("other", "different", "/v1/videos")
	select {
	case <-changed:
		t.Fatal("unrelated task woke the library")
	default:
	}
	video := create("mtask_video", "2", "/v1/videos")
	select {
	case <-changed:
	default:
		t.Fatal("creation did not wake the library")
	}
	create("mtask_image", "2", "/v1/images/generations")
	watch := fmt.Sprintf(`{"user_id":2,"kind":"video","watch":%q}`, initial.Cursor)
	for range 2 { // Two open tabs can catch up independently.
		p := query(watch)
		if p.Cursor != "mtask_image" || len(p.Tasks) != 1 || p.Tasks[0].TaskID != video.ID || p.Tasks[0].Status != StatusQueued || p.Tasks[0].CompletedAt != nil || len(p.Tasks[0].Files) != 0 {
			t.Fatal(p)
		}
	}
	video.Status, video.Progress = StatusProcessing, new(32.0)
	if err := store.Update(video); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ids, cursor := store.waitLibrary(ctx, "2", "mtask_image"); len(ids) != 0 || cursor != "mtask_image" {
		t.Fatal("progress was treated as a creation", ids, cursor)
	}
	now := time.Now()
	video.Status, video.CompletedAt, video.FilesAcknowledged = StatusFailed, &now, true
	if err := store.Update(video); err != nil {
		t.Fatal(err)
	}
	p := query(`{"user_id":2,"kind":"video"}`)
	if len(p.Tasks) != 1 || p.Tasks[0].Status != StatusFailed || !p.Tasks[0].CompletedAt.Equal(now) {
		t.Fatal(p)
	}
	for i := range 51 {
		create(fmt.Sprintf("new_%02d", i), "2", "/v1/videos")
	}
	if p := query(watch); p.Cursor != "" || len(p.Tasks) != 0 {
		t.Fatal("stale cursor should trigger a fresh page", p)
	}
	store.libraries["2"].lastSeen = time.Now().Add(-time.Hour)
	store.GC(24 * time.Hour)
	if len(store.libraries) != 0 {
		t.Fatal("inactive library retained")
	}
}

func TestLibraryTaskPagingAndScope(t *testing.T) {
	store := NewMemoryStore(nil)
	root := t.TempDir()
	tracker := NewTracker(store, nil, nil, nil)
	defer tracker.Stop()
	tracker.ConfigureFiles(root, 1024)
	h := NewManagementHandler(nil, store, tracker, "management")
	mux := http.NewServeMux()
	h.Register(mux)
	now := time.Now().UTC()
	for i := 0; i < 54; i++ {
		task := &Task{ID: fmt.Sprintf("mtask_%02d", i), UserID: "2", CreatedAt: now, Status: StatusFailed, CompletedAt: &now, FilesAcknowledged: true, InboundEndpoint: "/v1/videos", UpstreamTaskID: "private", Credential: "private"}
		switch i {
		case 53:
			task.UserID = "different"
		case 52:
			task.Status = StatusDownloading
			task.Progress = new(27.0)
		case 51:
			task.Status = StatusSucceeded
			task.CallbackState = CallbackConfirmed
			task.FilesAcknowledged = false
			task.Files = []ResultFile{{ID: "f0000", ContentType: "video/mp4", Remote: true}, {ID: "f0001", ContentType: "video/mp4"}}
			if err := os.MkdirAll(filepath.Join(root, task.ID), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, task.ID, "f0000.remote"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		case 50:
			task.Status = StatusSucceeded
		case 49:
			task.InboundEndpoint = "/v1/images/generations"
		}
		if err := store.Create(task); err != nil {
			t.Fatal(err)
		}
	}
	request := func(body string) ([]libraryTask, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/management/library/tasks", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer management")
		mux.ServeHTTP(w, r)
		var page struct {
			Tasks []libraryTask `json:"tasks"`
			Next  string        `json:"next_cursor"`
		}
		if w.Code != 200 || strings.Contains(w.Body.String(), "private") || json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return page.Tasks, page.Next
	}
	rows, next := request(`{"user_id":2,"kind":"video"}`)
	if len(rows) != 50 || next == "" || rows[0].TaskID != "mtask_52" || rows[0].CompletedAt != nil || *rows[0].Progress != 27 || len(rows[1].Files) != 1 || !rows[1].Files[0].Remote || *rows[1].Progress != 100 || rows[1].CompletedAt == nil || rows[2].TaskID != "mtask_48" || rows[2].CompletedAt == nil {
		t.Fatal(rows, next)
	}
	rows, next = request(fmt.Sprintf(`{"user_id":2,"kind":"video","after":%q}`, next))
	if len(rows) != 1 || rows[0].TaskID != "mtask_00" || next != "" {
		t.Fatal(rows, next)
	}
	rows, _ = request(`{"user_id":2,"ids":["mtask_52","mtask_53"]}`)
	if len(rows) != 1 || rows[0].TaskID != "mtask_52" {
		t.Fatal("owner filter", rows)
	}
}
