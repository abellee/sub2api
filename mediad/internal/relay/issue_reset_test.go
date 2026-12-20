package relay

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResetVideoIssuesPreservesTasksAndShowsNewFailures(t *testing.T) {
	f := newManualFixture(t)
	store := f.tr.store
	delayed := f.task("mtask_delayed")
	delayed.Status, delayed.CompletedAt = StatusProcessing, nil
	missed := f.task("mtask_duration")
	missed.Status, missed.CallbackState, missed.FilesAcknowledged = StatusSucceeded, CallbackExhausted, false
	missed.VideoArchives = map[string]videoArchive{"file": {Source: "https://up.example/a", URL: "https://r2.example/a"}}
	image := f.task("mtask_image")
	image.Schema = testSchema()
	before := map[string][]byte{}
	for _, task := range []*Task{f.task("mtask_old"), delayed, missed, image} {
		if err := store.Create(task); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(store.root, task.ID+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = data
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, httptest.NewRequest("POST", "/management/tasks/issues/reset", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	if raw := f.request(t, "issues/reset", "{}", 200); !strings.Contains(raw, `"newly_hidden":2`) {
		t.Fatal(raw)
	}
	for path, data := range before {
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(data, after) {
			t.Fatalf("task changed: %s", path)
		}
	}
	if len(f.callbacks) != 0 || f.queries.Load() != 0 || f.uploads.Load() != 0 {
		t.Fatal("unexpected side effect")
	}
	reopened, err := NewDiskStore(store.root)
	if err != nil {
		t.Fatal(err)
	}
	f.mux = http.NewServeMux()
	NewManagementHandler(nil, reopened, f.tr, "test").Register(f.mux)
	for _, q := range []string{"issues", "issues?q=mtask_old", "issues?kind=settlement&q=2"} {
		raw := f.request(t, q, "", 200)
		if !strings.Contains(raw, `"total":0`) || !strings.Contains(raw, `"counts":{}`) {
			t.Fatal(raw)
		}
	}
	delayed.Status = StatusFailed
	if err := reopened.Update(delayed); err != nil {
		t.Fatal(err)
	}
	fresh := f.task("mtask_new")
	fresh.ErrorCode = "recovery_expired"
	if err := reopened.Create(fresh); err != nil {
		t.Fatal(err)
	}
	raw := f.request(t, "issues?q=2&kind=failed&page_size=1&page=2", "", 200)
	var page struct {
		Tasks  []taskIssue
		Total  int
		Counts map[string]int
	}
	if json.Unmarshal([]byte(raw), &page) != nil || page.Total != 1 || len(page.Tasks) != 1 || page.Tasks[0].ID != delayed.ID || page.Counts["timeout"] != 1 || page.Counts["failed"] != 1 {
		t.Fatal(raw)
	}
	if raw := f.request(t, "issues/reset", "{}", 200); !strings.Contains(raw, `"hidden":4`) {
		t.Fatal(raw)
	}
	if raw := f.request(t, "issues", "", 200); !strings.Contains(raw, `"total":0`) {
		t.Fatal(raw)
	}
	if err := os.Rename(filepath.Join(store.root, "views", "video-issues.json"), filepath.Join(store.root, "views", "previous")); err != nil {
		t.Fatal(err)
	}
	if raw := f.request(t, "issues", "", 200); !strings.Contains(raw, `"total":4`) {
		t.Fatal(raw)
	}
}
