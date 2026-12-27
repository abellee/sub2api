package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTaskNotificationStagesAndResume(t *testing.T) {
	dir := t.TempDir()
	store, err := NewDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	task := testVideo(now)
	task.Status = StatusQueued
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	received := make(chan map[string]any, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Media-Event") != "task.notification" || r.Header.Get("X-Media-Signature") == "" {
			t.Error("unsigned or unexpected event")
		}
		var m map[string]any
		if json.NewDecoder(r.Body).Decode(&m) != nil {
			t.Error("invalid payload")
		}
		received <- m
		w.WriteHeader(204)
	}))
	defer server.Close()
	tr := NewTracker(store, nil, nil, nil)
	defer tr.Stop()
	tr.ConfigureDownloads("https://files.example")
	if err := tr.SetCallback(CallbackConfig{Enabled: true, URL: server.URL, Secret: "internal"}); err != nil {
		t.Fatal(err)
	}
	if err := tr.hooks.update(task.Video.Key, func(s *videoSubscription) { s.Secret = "key2"; s.Enabled = true; s.Verified = true }); err != nil {
		t.Fatal(err)
	}
	notify := func(stage, event string) {
		e := videoEvent{ID: event, ClientID: task.ID, ProviderID: "provider-2", Status: stage, Event: "video." + event}
		if signedVideo(tr, "key2", e, time.Now()).Code != 204 {
			t.Fatal(stage)
		}
	}
	expect := func(stage string) map[string]any {
		select {
		case m := <-received:
			b, _ := json.Marshal(m)
			if m["task_id"] != task.ID || m["status"] != stage || m["user_id"] != "2" || strings.Contains(string(b), "provider-2") {
				t.Fatalf("wrong notice %s", b)
			}
			return m
		case <-time.After(3 * time.Second):
			t.Fatal("missing", stage)
			return nil
		}
	}
	notify("submit_unknown", "submit_unknown")
	notify("accepted", "accepted")
	notify("accepted", "accepted")
	notify("completed", "succeeded")
	expect("submit_unknown")
	expect("accepted")
	tr.wg.Wait()
	select {
	case <-received:
		t.Fatal("premature success")
	default:
	}
	// A stale poll worker must retain the current queue when it saves its result.
	task.Status = StatusSucceeded
	task.CallbackState = CallbackConfirmed
	task.DownloadToken = "private"
	task.Files = []ResultFile{{ID: "f0001", ContentType: "video/mp4", Direct: true, DownloadURL: "https://provider.invalid/video"}}
	if err := store.Update(task); err != nil {
		t.Fatal(err)
	}
	restart, err := NewDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	next := NewTracker(restart, nil, nil, nil)
	defer next.Stop()
	next.ConfigureDownloads("https://files.example")
	if err := next.SetCallback(CallbackConfig{Enabled: true, URL: server.URL, Secret: "internal"}); err != nil {
		t.Fatal(err)
	}
	next.ResumeAll()
	m := expect("succeeded")
	urls := m["urls"].([]any)
	if len(urls) != 1 || !strings.HasPrefix(urls[0].(string), "https://files.example/downloads/mtask_2/f0001.mp4?token=") {
		t.Fatal(urls)
	}
	next.wg.Wait()
	saved, _ := restart.Get(task.ID)
	if len(saved.Video.Inbox.Notifications) != 0 {
		t.Fatal("notice not acknowledged")
	}
}

func TestTaskNotificationLateFailure(t *testing.T) {
	store := NewMemoryStore(nil)
	task := testVideo(time.Now())
	task.Status = StatusFailed
	task.CallbackState = CallbackConfirmed
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	if task.noticeReady() {
		t.Fatal("polling alone must not notify")
	}
	e := videoEvent{ID: "f", ClientID: task.ID, ProviderID: "provider-2", Status: "failed"}
	if code, _ := store.recordVideo(task.Video.Key, e, time.Now()); code != 204 {
		t.Fatal(code)
	}
	got, _ := store.Get(task.ID)
	if !got.noticeReady() {
		t.Fatal("missing late callback")
	}
}
