package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyImage(id string) *Task {
	then := time.Now().UTC().Add(-48 * time.Hour)
	return &Task{ID: id, UserID: "2", KeyID: "2", Schema: &Schema{}, CreatedAt: then, CompletedAt: &then, Status: StatusSucceeded,
		CallbackState: CallbackConfirmed, IdempotencyKey: "key-" + id, Fingerprint: "same", Credential: "private", DownloadToken: "download",
		Files: []ResultFile{{ID: "f0000", Remote: true, ContentType: "image/png"}}}
}

func TestHistoricalImageRestartAndDeletion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "tasks")
	store, err := NewDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	task := historyImage("mtask_history")
	media := filepath.Join(root, "media")
	if err = os.MkdirAll(filepath.Join(media, task.ID), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(media, task.ID, "f0000.remote")
	if err = os.WriteFile(path, []byte("private mapping"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.Create(task); err != nil {
		t.Fatal(err)
	}
	if n := store.GC(time.Hour); n != 0 {
		t.Fatal("history deleted")
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			store, err = NewDiskStore(dir)
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(store.tasks) != 0 || len(store.history.byID) != 1 || !store.hasTasks(true) || !store.hasTasks(false) {
			t.Fatal("expected only a history index")
		}
		if store.Create(task) == nil {
			t.Fatal("history overwritten")
		}
		if len(store.pendingWork(true))+len(store.pendingWork(false)) != 0 {
			t.Fatal("resumed completed task")
		}
		got, ok := store.FindByIdempotencyKey(task.IdempotencyKey)
		if !ok || got.Fingerprint != "same" || got.UserID != "2" {
			t.Fatal("lost duplicate")
		}
		got.Credential = "changed"
		got, ok = store.Get(task.ID)
		if !ok || got.Credential != "private" || len(store.tasks) != 0 {
			t.Fatal("read populated active map or mutated disk")
		}
		public, ok := store.PublicTask(task.ID)
		if !ok || public.Credential != "" || public.DownloadToken != "download" {
			t.Fatal("wrong public projection")
		}
		_, release, err := store.openDownloads(media, public, public.Files)
		if err != nil {
			t.Fatal(err)
		}
		err = store.deleteResultFile(task.ID, "f0000", "2", media)
		release()
		if !errors.Is(err, errDownloadProtected) {
			t.Fatal("transfer unprotected", err)
		}
	}
	if err = store.deleteResultFile(task.ID, "f0000", "2", media); err != nil {
		t.Fatal(err)
	}
	got, ok := store.Get(task.ID)
	if !ok || !got.FilesAcknowledged || len(store.history.byID)+len(store.history.byOwner)+len(store.history.byKey) != 0 {
		t.Fatal("stale history after delete")
	}
	if err = store.Update(task); err != nil {
		t.Fatal(err)
	}
	got, _ = store.Get(task.ID)
	if len(got.Files) > 0 || !got.FilesAcknowledged {
		t.Fatal("stale update restored deleted file")
	}
}

func TestHistoryEligibilityAndReadFailure(t *testing.T) {
	root := t.TempDir()
	s, err := NewDiskStore(root)
	if err != nil {
		t.Fatal(err)
	}
	for id, adjust := range map[string]func(*Task){
		"archived":   func(x *Task) { x.Schema.Response.Usage.Unit = UnitToken },
		"active":     func(x *Task) { x.CreatedAt = time.Now() },
		"pending":    func(x *Task) { x.CallbackState = CallbackPending },
		"video":      func(x *Task) { x.Video = &videoWatch{} },
		"mixed":      func(x *Task) { x.Files = append(x.Files, ResultFile{ID: "f0001"}) },
		"incomplete": func(x *Task) { x.CompletedAt = nil },
		"local":      func(x *Task) { x.Files[0].Remote = false },
	} {
		x := historyImage(id)
		adjust(x)
		if err = s.Create(x); err != nil {
			t.Fatal(err)
		}
	}
	s.GC(time.Hour)
	if len(s.history.byID) != 1 || len(s.tasks) != 6 || len(s.pendingWork(true)) != 1 {
		t.Fatal("unexpected index or resume set")
	}
	if err = os.WriteFile(filepath.Join(root, "archived.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.lookupKey("key-archived"); err == nil {
		t.Fatal("unreadable duplicate treated as missing")
	}
	if err = s.Update(historyImage("archived")); err == nil {
		t.Fatal("unreadable task overwritten")
	}
	if _, err = NewDiskStore(root); err == nil {
		t.Fatal("ignored damaged snapshot")
	}
}

func TestHistoricalImageLibraryPage(t *testing.T) {
	dir := t.TempDir()
	media := t.TempDir()
	for i := 0; i < 52; i++ {
		x := historyImage(fmt.Sprintf("mtask_page%02d", i))
		x.CreatedAt = time.Now().Add(-time.Duration(52-i) * time.Hour)
		if i == 51 {
			x.CreatedAt = time.Now()
		}
		if err := WriteState(filepath.Join(dir, x.ID+".json"), x); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(media, x.ID), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(media, x.ID, "f0000.remote"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	tracker := NewTracker(s, nil, nil, nil)
	defer tracker.Stop()
	tracker.ConfigureFiles(media, 1024)
	h := NewManagementHandler(nil, s, tracker, "management")
	page := func(extra string) ([]libraryTask, string) {
		w := httptest.NewRecorder()
		h.handleLibraryTasks(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"user_id":2,`+extra+`}`)))
		var body struct {
			Tasks []libraryTask `json:"tasks"`
			Next  string        `json:"next_cursor"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal(w.Body.String())
		}
		return body.Tasks, body.Next
	}
	rows, after := page(`"kind":"image"`)
	if len(rows) != 50 || after == "" || rows[0].TaskID != "mtask_page51" {
		t.Fatal("bad first page")
	}
	rows, after = page(fmt.Sprintf(`"after":%q`, after))
	if len(rows) != 2 || after != "" || rows[1].TaskID != "mtask_page00" {
		t.Fatal("bad history cursor")
	}
	rows, _ = page(`"ids":["mtask_page00"]`)
	if len(rows) != 1 || !rows[0].Files[0].Remote || len(s.tasks) != 1 {
		t.Fatal("lookup loaded history into active map")
	}
	if rows, _ = page(`"kind":"video"`); len(rows) != 0 {
		t.Fatal("unexpected video")
	}
}
