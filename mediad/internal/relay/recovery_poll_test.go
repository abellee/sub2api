package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mediad/internal/config"
)

func recoveryPollFixture(t *testing.T, upstream http.HandlerFunc) (*Tracker, *Task, *ManagementHandler) {
	t.Helper()
	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)
	store, err := NewDiskStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.OpenSettings(filepath.Join(t.TempDir(), "settings.json"), config.Config{PersistCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	schema := testSchema()
	schema.Upstream.Query = &CallSpec{Method: "GET", Path: "/tasks/{task_id}", PollIntervalSeconds: 60, MaxPollSeconds: 1}
	schema.Response.Status = "status"
	schema.Response.Usage.Quantity = float64(29)
	schema.Response.Usage.Unit = "second"
	schema.Response.Result = map[string]string{"files": "url"}
	since := time.Now()
	task := &Task{ID: "mtask_recovery_poll", UpstreamTaskID: "existing", UpstreamURL: up.URL, Schema: schema, SchemaID: schema.ID,
		Status: StatusRecoveryRequired, RecoveryAt: &since, CreatedAt: since.Add(-time.Hour), UserID: "2", KeyID: "2", CallbackState: CallbackPending,
		Credential: "test", ErrorMessage: "poll_timeout", Request: &UpstreamRequest{Method: "POST", URL: up.URL, Body: []byte(`{}`)}}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	tracker := NewTracker(store, nil, up.Client(), nil)
	t.Cleanup(tracker.Stop)
	management := NewManagementHandler(nil, store, tracker, "test")
	management.Settings = settings
	management.Register(http.NewServeMux())
	return tracker, task, management
}

func setRecoveryPoll(t *testing.T, management *ManagementHandler, body string) {
	t.Helper()
	w := httptest.NewRecorder()
	management.handleConfig(w, httptest.NewRequest("PUT", "/management/config", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("config save: %d %s", w.Code, w.Body.String())
	}
}

func awaitRecoveryWorkerExit(t *testing.T, tracker *Tracker) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tracker.activeMu.Lock()
		active := len(tracker.active)
		tracker.activeMu.Unlock()
		if active == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("recovery query worker did not stop")
}

func TestRecoveryPollingLiveEnableQueriesAndSettlesWithoutResubmission(t *testing.T) {
	queries := make(chan time.Time, 4)
	var calls atomic.Int32
	tracker, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/tasks/existing" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("recovery did not query the existing task with its original credentials")
		}
		queries <- time.Now()
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(403)
		case 2:
			w.Write([]byte(`{"status":"processing"}`))
		default:
			w.Write([]byte(`{"status":"completed","url":"https://example.test/video.mp4"}`))
		}
	})
	if tracker.ResumeAll() != 0 {
		t.Fatal("default settings started recovery polling")
	}
	callbacks := make(chan map[string]any, 1)
	cb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		json.NewDecoder(r.Body).Decode(&payload)
		callbacks <- payload
		w.WriteHeader(200)
	}))
	defer cb.Close()
	if err := tracker.SetCallback(CallbackConfig{URL: cb.URL, Secret: "test", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	setRecoveryPoll(t, management, `{"recovery_poll_interval_seconds":1}`)
	saved := awaitTask(t, tracker.store, task.ID, func(task *Task) bool { return task.CallbackState == CallbackConfirmed })
	if saved.Status != StatusSucceeded || saved.Usage.Quantity != 29 || !saved.RecoveryAt.Equal(*task.RecoveryAt) {
		t.Fatal("recovery did not preserve the window or normal completion", saved)
	}
	var previous time.Time
	for range 3 {
		at := <-queries
		if !previous.IsZero() && at.Sub(previous) < 900*time.Millisecond {
			t.Fatal("recovery interval was ignored")
		}
		previous = at
	}
	select {
	case payload := <-callbacks:
		if payload["status"] != StatusSucceeded || payload["usage"].(map[string]any)["quantity"] != float64(29) {
			t.Fatal("missing normal settlement notification", payload)
		}
	default:
		t.Fatal("missing settlement callback")
	}
}

func TestRecoveryPollingSkipsUnqueryableAndExpiredTasks(t *testing.T) {
	for _, reason := range []string{"no_task_id", "no_query", "expired"} {
		t.Run(reason, func(t *testing.T) {
			var calls atomic.Int32
			tracker, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) })
			switch reason {
			case "no_task_id":
				task.UpstreamTaskID = ""
			case "no_query":
				task.Schema.Upstream.Query = nil
			case "expired":
				old := time.Now().Add(-recoveryLifetime)
				task.RecoveryAt = &old
			}
			if err := tracker.store.Update(task); err != nil {
				t.Fatal(err)
			}
			setRecoveryPoll(t, management, `{"recovery_poll_interval_seconds":1}`)
			awaitRecoveryWorkerExit(t, tracker)
			if calls.Load() != 0 {
				t.Fatal("unqueryable or expired task contacted upstream")
			}
			if reason == "expired" {
				tracker.ExpireRecovery()
				saved, _ := tracker.store.Get(task.ID)
				if saved.ErrorCode != "recovery_expired" || saved.Usage != nil || saved.Credential != "" {
					t.Fatal("30-minute expiry behavior changed")
				}
			}
		})
	}
}

func TestRecoveryQueryErrorsDoNotExtendExpiry(t *testing.T) {
	var calls atomic.Int32
	tracker, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(403)
	})
	since := time.Now().Add(-recoveryLifetime + 400*time.Millisecond)
	task.RecoveryAt = &since
	if err := tracker.store.Update(task); err != nil {
		t.Fatal(err)
	}
	setRecoveryPoll(t, management, `{"recovery_poll_interval_seconds":1}`)
	awaitRecoveryWorkerExit(t, tracker)
	if calls.Load() != 1 {
		t.Fatal("recovery polling ignored the remaining verification window", calls.Load())
	}
	tracker.ExpireRecovery()
	saved, _ := tracker.store.Get(task.ID)
	if saved.ErrorCode != "recovery_expired" || saved.Usage != nil || !saved.RecoveryAt.Equal(since) {
		t.Fatal("query errors extended the recovery window or billed a failed task")
	}
}

func TestRecoveryPollingResumesAfterRestartAndStopsWhenDisabled(t *testing.T) {
	queries := make(chan struct{}, 4)
	tracker, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) {
		queries <- struct{}{}
		w.Write([]byte(`{"status":"processing"}`))
	})
	next := management.Settings.Active()
	next.RecoveryPollIntervalSeconds = 1
	if err := management.Settings.Update(next); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewDiskStore(tracker.store.root)
	if err != nil {
		t.Fatal(err)
	}
	tracker.store = restarted
	if tracker.ResumeAll() != 1 {
		t.Fatal("saved recovery task was not resumed")
	}
	select {
	case <-queries:
	case <-time.After(3 * time.Second):
		t.Fatal("saved recovery task was not queried")
	}
	setRecoveryPoll(t, management, `{"recovery_poll_interval_seconds":0}`)
	select {
	case <-queries:
		t.Fatal("disabled recovery polling kept querying")
	case <-time.After(1200 * time.Millisecond):
	}
	saved, _ := tracker.store.Get(task.ID)
	if saved.Status != StatusRecoveryRequired || !saved.RecoveryAt.Equal(*task.RecoveryAt) {
		t.Fatal("disabled polling changed recovery status or deadline")
	}
}

func TestPollTimeoutContinuesWithRecoveryInterval(t *testing.T) {
	queried := make(chan struct{}, 4)
	var calls atomic.Int32
	tracker, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) {
		queried <- struct{}{}
		if calls.Add(1) == 1 {
			w.WriteHeader(403)
			return
		}
		w.Write([]byte(`{"status":"completed"}`))
	})
	task.Status = StatusProcessing
	task.RecoveryAt = nil
	if err := tracker.store.Update(task); err != nil {
		t.Fatal(err)
	}
	setRecoveryPoll(t, management, `{"recovery_poll_interval_seconds":1}`)
	saved := awaitTask(t, tracker.store, task.ID, func(task *Task) bool { return task.Status == StatusSucceeded })
	if calls.Load() != 2 || saved.RecoveryAt == nil || saved.Usage.Quantity != 29 {
		t.Fatal("poll timeout did not continue querying in recovery")
	}
}
