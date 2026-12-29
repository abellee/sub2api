package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testVideo(now time.Time) *Task {
	schema := lookupTestSchema()
	schema.Upstream.Query.MaxPollSeconds = 3600
	return &Task{ID: "mtask_2", UserID: "2", KeyID: "2", AccountID: 2, Schema: schema, SchemaID: schema.ID, CreatedAt: now, PollStartedAt: now, Status: StatusProcessing, CallbackState: CallbackPending, UpstreamURL: happyWanProvider, Credential: "test-key", QueryByTaskID: true, Video: &videoWatch{Subscribed: true, Key: videoKey("test-key")}}
}
func signedVideo(tr *Tracker, secret string, e videoEvent, timestamp time.Time) *httptest.ResponseRecorder {
	b, _ := json.MarshalIndent(e, "", "  ")
	return signedVideoBody(tr, secret, e.ID, b, timestamp)
}

func signedVideoBody(tr *Tracker, secret, eventID string, b []byte, timestamp time.Time) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/shouling/callback", strings.NewReader(string(b)))
	stamp := fmt.Sprint(timestamp.Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "."))
	mac.Write(b)
	r.Header.Set("X-Video-Timestamp", stamp)
	r.Header.Set("X-Video-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
	r.Header.Set("X-Video-Event-ID", eventID)
	w := httptest.NewRecorder()
	tr.receiveVideo(w, r)
	return w
}

func TestVideoOverviewIncludesUntrackedVideoWithoutCountingEvents(t *testing.T) {
	store := NewMemoryStore(nil)
	tr := NewTracker(store, nil, nil, nil)
	defer tr.Stop()
	h := NewManagementHandler(nil, store, tr, "admin")
	now := time.Now()
	old := testVideo(now.Add(-7 * time.Minute))
	old.ID, old.UpstreamTaskID = "mtask_old", "provider_old"
	old.Video, old.QueryByTaskID = nil, false
	old.Status, old.CompletedAt, old.CallbackState = StatusSucceeded, &now, CallbackConfirmed
	old.Parameters = map[string]any{"duration": "4"}
	old.Usage = &Usage{Unit: UnitSecond, Quantity: 4}
	old.ManualSettlement = &manualSettlement{AdminID: 2, Seconds: 4}
	live := testVideo(now)
	live.Video.Source = "callback"
	live.Video.Inbox = videoInbox{ProviderID: "provider_new", Status: "completed", IDs: []string{"event"}}
	live.Usage = &Usage{Unit: UnitSecond, Quantity: 4, VideoTotalSeconds: 8.25}
	image := &Task{ID: "mtask_image", Schema: testSchema(), UserID: "2"}
	for _, task := range []*Task{old, live, image} {
		if err := store.Create(task); err != nil {
			t.Fatal(err)
		}
	}
	search := func(q string) []videoRow {
		t.Helper()
		w := httptest.NewRecorder()
		h.videoOverview(w, httptest.NewRequest("GET", "/management/shouling?q="+q, nil))
		var result struct {
			Tasks                           []videoRow
			Notified, Polled, Unknown, Late int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || strings.Contains(w.Body.String(), "test-key") ||
			result.Notified != 1 || result.Polled != 0 || result.Unknown != 0 || result.Late != 0 {
			t.Fatal(q, w.Body.String())
		}
		return result.Tasks
	}
	if rows := search(""); len(rows) != 2 || rows[0].ID != live.ID || rows[0].Events != 1 || rows[0].UsageSeconds != 8.25 || rows[0].DurationSource != "bill" || rows[1].ID != old.ID {
		t.Fatalf("unexpected list: %+v", rows)
	}
	for _, q := range []string{old.ID, old.UpstreamTaskID} {
		rows := search(q)
		if len(rows) != 1 || rows[0].ID != old.ID || rows[0].State != "untracked" || rows[0].Source != "" ||
			rows[0].RequestedSeconds != 4 || rows[0].UsageSeconds != 4 || rows[0].DurationSource != "manual" ||
			rows[0].Callback != CallbackConfirmed || rows[0].Seconds != 420 {
			t.Fatalf("search %s: %+v", q, rows)
		}
	}
	if saved, _ := store.Get(old.ID); saved.Video != nil || saved.CallbackState != CallbackConfirmed {
		t.Fatal("listing altered the original task")
	}
}

func TestShoulingLookupSchedule(t *testing.T) {
	now := time.Now()
	task := testVideo(now)
	tr := NewTracker(NewMemoryStore(nil), nil, nil, nil)
	defer tr.Stop()
	tr.hooks.update(task.Video.Key, func(s *videoSubscription) { s.Enabled = true; s.Verified = true })
	due := func() time.Time { return tr.videoDue(task, 10*time.Second, now.Add(time.Hour)) }
	if due().Sub(now) != time.Minute {
		t.Fatal("healthy callback interval")
	}
	task.Video.Unknown = true
	for n, sec := range []int{5, 10, 20, 30, 60, 60} {
		task.Video.Queries = n
		if due().Sub(now) != time.Duration(sec)*time.Second {
			t.Fatal("unknown interval", n)
		}
	}
	task.Video.Unknown = false
	tr.videoResultSource(task)
	if due().Sub(now) != 10*time.Second {
		t.Fatal("did not resume normal polling")
	}
	if lookupState(task, task.Schema, []byte(`{}`), 404, "query") != errReviewLookup {
		t.Fatal("generic 404 was retried")
	}
	if lookupState(task, task.Schema, []byte(`{"code":"task_not_exist"}`), 400, "query") != errLookupMissing {
		t.Fatal("legacy missing response")
	}
}

func TestShoulingConfigAndVerification(t *testing.T) {
	store := NewMemoryStore(nil)
	tr := NewTracker(store, nil, nil, nil)
	defer tr.Stop()
	path := filepath.Join(t.TempDir(), "shouling.json")
	if err := tr.LoadVideoHooks(path); err != nil {
		t.Fatal(err)
	}
	h := NewManagementHandler(nil, store, tr, "admin")
	var secret string
	tr.client = &http.Client{Transport: creativeFetch(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != happyWanProvider+"/v1/video-callback" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("wrong account")
		}
		if r.Method == "PUT" {
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["url"] != shoulingURL || len(payload["secret"]) != 64 {
				t.Fatal("bad registration")
			}
			secret = payload["secret"]
			event := videoEvent{ID: "verify-2", Event: "video.verify", Challenge: "Echo #2"}
			if signedVideo(tr, "wrong", event, time.Now()).Code != 401 || signedVideo(tr, secret, event, time.Now().Add(-6*time.Minute)).Code != 401 {
				t.Fatal("bad signature accepted")
			}
			w := signedVideo(tr, secret, event, time.Now())
			if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"challenge":"Echo #2"}` {
				t.Fatal(w.Code, w.Body.String())
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"enabled":%t}`, r.Method != "DELETE")))}, nil
	})}
	for _, action := range []string{"enable", "check", "disable"} {
		r := httptest.NewRequest("POST", "/management/shouling", strings.NewReader(fmt.Sprintf(`{"action":%q,"account_id":2,"credential":"test-key"}`, action)))
		w := httptest.NewRecorder()
		h.configureVideo(w, r)
		if w.Code != 200 || tr.hooks.get(videoKey("test-key")).healthy() != (action != "disable") {
			t.Fatal(action, w.Body.String())
		}
		w = httptest.NewRecorder()
		h.videoOverview(w, httptest.NewRequest("GET", "/management/shouling", nil))
		if strings.Contains(w.Body.String(), shoulingURL) {
			t.Fatal("callback URL exposed in overview")
		}
		if strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), "test-key") || strings.Contains(w.Body.String(), videoKey("test-key")) {
			t.Fatal("secret leaked")
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "test-key") {
		t.Fatal("credential persisted in subscription")
	}
}

func TestShoulingEarlyTerminalRestartAndReplay(t *testing.T) {
	root := t.TempDir()
	store, err := NewDiskStore(root)
	if err != nil {
		t.Fatal(err)
	}
	task := testVideo(time.Now())
	task.Status = StatusSubmitting
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	event := videoEvent{Event: "video.succeeded", Status: "completed", ClientID: task.ID, ProviderID: "task_2", ID: "event-2"}
	if code, _ := store.recordVideo("other-key", event, time.Now()); code != 404 {
		t.Fatal("cross-account event accepted")
	}
	if code, _ := store.recordVideo(task.Video.Key, event, time.Now()); code != 204 {
		t.Fatal(code)
	}
	// A stale create response must not erase the notification.
	task.UpstreamTaskID = "task_2"
	task.Status = StatusProcessing
	if err := store.Update(task); err != nil {
		t.Fatal(err)
	}
	store, err = NewDiskStore(root)
	if err != nil {
		t.Fatal(err)
	}
	var queries, settlements atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Media-Event") == "task.completed" {
			settlements.Add(1)
		}
		w.WriteHeader(200)
	}))
	defer up.Close()
	tr := NewTracker(store, nil, &http.Client{Transport: creativeFetch(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "shoulingai.du4s.com" {
			return http.DefaultTransport.RoundTrip(r)
		}
		queries.Add(1)
		if r.Method != "GET" || r.URL.Path != "/v1/videos/task_2" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("wrong lookup")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"completed","id":"task_2","client_task_id":"mtask_2","url":"https://example.org/video.mp4"}`))}, nil
	})}, nil)
	defer tr.Stop()
	if err := tr.SetCallback(CallbackConfig{Enabled: true, URL: up.URL, Secret: "secret", MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	if err := tr.hooks.update(task.Video.Key, func(s *videoSubscription) { s.Secret = "key2"; s.Enabled = true; s.Verified = true }); err != nil {
		t.Fatal(err)
	}
	tr.ResumeAll()
	awaitRecoveryWorkerExit(t, tr)
	if signedVideo(tr, "key2", event, time.Now()).Code != 204 {
		t.Fatal("duplicate rejected")
	}
	event.ID, event.Event, event.Status = "older", "video.accepted", "accepted"
	if signedVideo(tr, "key2", event, time.Now()).Code != 204 {
		t.Fatal("late event rejected")
	}
	got, _ := store.Get(task.ID)
	if got.Status != StatusSucceeded || got.Video.Source != "callback" || got.Video.Inbox.Status != "completed" || queries.Load() != 1 || settlements.Load() != 1 || got.CallbackState != CallbackConfirmed {
		t.Fatal(got.Status, got.Video, queries.Load(), settlements.Load(), got.CallbackState)
	}
}

func TestShoulingNotStartedRequiresMissingOriginal(t *testing.T) {
	for _, mode := range []string{"not-started", "unmarked", "exists", "unknown", "conflict", "dns"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			task := testVideo(now)
			task.Status = StatusQueued
			task.Video.Subscribed = false
			task.Request = &UpstreamRequest{Method: "POST", URL: happyWanProvider + "/v1/videos", Body: []byte(`{"client_task_id":"mtask_2"}`), Header: http.Header{"Authorization": {"Bearer test-key"}}}
			store := NewMemoryStore(nil)
			if err := store.Create(task); err != nil {
				t.Fatal(err)
			}
			posts, gets := 0, 0
			tr := NewTracker(store, nil, &http.Client{Transport: creativeFetch(func(r *http.Request) (*http.Response, error) {
				res := func(code int, body string) (*http.Response, error) {
					return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				if r.Header.Get("Authorization") != "Bearer test-key" {
					t.Fatal("changed key")
				}
				if r.Method == "POST" {
					posts++
					b, _ := io.ReadAll(r.Body)
					if string(b) != `{"client_task_id":"mtask_2"}` {
						t.Fatal("body changed")
					}
					if posts > 1 {
						return res(200, `{"id":"task_2"}`)
					}
					if mode == "dns" {
						return nil, &net.DNSError{Name: "provider.invalid", Err: "timeout"}
					}
					resp, _ := res(503, `{"code":"system_cpu_overloaded"}`)
					if mode != "unmarked" {
						resp.Header.Set("X-Video-Submission", "not-started")
						resp.Header.Set("Retry-After", "12")
					}
					return resp, nil
				}
				gets++
				if gets == 1 {
					if r.URL.Path != "/v1/videos/mtask_2" {
						t.Fatal(r.URL.Path)
					}
					switch mode {
					case "exists":
						return res(200, `{"id":"task_2","status":"failed"}`)
					case "unknown":
						return res(200, `{"id":"task_2","client_task_id":"mtask_2","submission_status":"submit_unknown"}`)
					case "conflict":
						return res(409, `{}`)
					default:
						return res(404, `{"code":"task_not_exist"}`)
					}
				}
				return res(200, `{"id":"task_2","status":"failed"}`)
			})}, nil)
			defer tr.Stop()
			tr.now = func() time.Time { return now }
			tr.submit(task, task.Schema)
			got, _ := store.Get(task.ID)
			if got.Status != StatusProcessing {
				t.Fatal(got.Status)
			}
			if mode == "not-started" && tr.videoDue(got, time.Second, now.Add(time.Hour)).Sub(now) != 12*time.Second {
				t.Fatal("Retry-After ignored")
			}
			tr.now = func() time.Time { now = now.Add(time.Minute); return now }
			tr.trackLoop(task.ID)
			want := 1
			if mode == "not-started" {
				want = 2
			}
			if posts != want || gets == 0 {
				t.Fatal(posts, gets)
			}
		})
	}
}

func TestVideoCallbackWaitAppliesToExistingTasks(t *testing.T) {
	var queries atomic.Int32
	tr, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/tasks/existing" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		queries.Add(1)
		io.WriteString(w, `{"status":"unknown","submission_status":"submit_unknown"}`)
	})
	task.Video = &videoWatch{Subscribed: true, Dormant: true}
	task.QueryByTaskID = true
	task.CreatedAt = task.RecoveryAt.Add(-time.Hour)
	if err := tr.store.Update(task); err != nil {
		t.Fatal(err)
	}
	now := task.CreatedAt.Add(3 * time.Hour)
	tr.now = func() time.Time { return now }
	save := func(hours int) {
		t.Helper()
		setRecoveryPoll(t, management, fmt.Sprintf(`{"video_callback_wait_hours":%d}`, hours))
		awaitRecoveryWorkerExit(t, tr)
	}
	check := func() *Task {
		t.Helper()
		tr.ExpireRecovery()
		awaitRecoveryWorkerExit(t, tr)
		got, _ := tr.store.Get(task.ID)
		return got
	}

	save(2)
	if queries.Load() != 1 {
		t.Fatal("shortening the wait did not trigger a final lookup")
	}
	// An administrator can extend the deadline between the last query and cleanup.
	save(6)
	if got := check(); got.Status != StatusRecoveryRequired || queries.Load() != 1 {
		t.Fatal("expired using the previous deadline", got.Status, queries.Load())
	}
	now = task.CreatedAt.Add(6 * time.Hour)
	check()
	got := check()
	if got.ErrorCode != "recovery_expired" || !strings.Contains(got.ErrorMessage, "6-hour") || queries.Load() != 2 {
		t.Fatal("new deadline did not trigger exactly one final lookup", got.ErrorMessage, queries.Load())
	}
}

func TestVideoCallbackWaitShorterThanRecovery(t *testing.T) {
	tr, task, management := recoveryPollFixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"status":"processing"}`)
	})
	task.Video = &videoWatch{Subscribed: true}
	if err := tr.store.Update(task); err != nil {
		t.Fatal(err)
	}
	tr.now = func() time.Time { return *task.RecoveryAt }
	setRecoveryPoll(t, management, `{"video_callback_wait_hours":1}`)
	awaitRecoveryWorkerExit(t, tr)
	tr.ExpireRecovery()
	awaitRecoveryWorkerExit(t, tr)
	got, _ := tr.store.Get(task.ID)
	if got.ErrorCode != "recovery_expired" || got.Video.Queries != 1 {
		t.Fatal("unexpected extra recovery period", got.Status, got.Video.Queries)
	}
}

func TestVideoCallbackWaitProtectsFailedRecords(t *testing.T) {
	tr, _, management := recoveryPollFixture(t, nil)
	task := testVideo(time.Now().Add(-3 * time.Hour))
	task.Status, task.CallbackState, task.FilesAcknowledged = StatusFailed, CallbackConfirmed, true
	if err := tr.store.Create(task); err != nil {
		t.Fatal(err)
	}
	if tr.store.GC(time.Hour) != 0 {
		t.Fatal("removed a failed video while waiting for a late callback")
	}
	setRecoveryPoll(t, management, `{"video_callback_wait_hours":2}`)
	awaitRecoveryWorkerExit(t, tr)
	if tr.store.GC(time.Hour) != 1 {
		t.Fatal("expired video was still protected by the old deadline")
	}
}

func TestShoulingRecoveryWindowAndLateSuccess(t *testing.T) {
	now := time.Now()
	for _, mode := range []string{"late", "expired", "failed"} {
		t.Run(mode, func(t *testing.T) {
			store := NewMemoryStore(nil)
			task := testVideo(now.Add(-2 * time.Hour))
			since := now.Add(-time.Hour)
			task.RecoveryAt = &since
			task.Status = StatusRecoveryRequired
			task.Request = &UpstreamRequest{Body: []byte("discard me")}
			if mode == "failed" {
				task.Status = StatusFailed
				task.CallbackState = CallbackConfirmed
			}
			if err := store.Create(task); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			tr := NewTracker(store, nil, &http.Client{Transport: creativeFetch(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if r.Method != "GET" {
					t.Error("resubmitted")
				}
				status := "completed"
				if mode == "expired" {
					status = "processing"
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":"task_2","status":%q}`, status)))}, nil
			})}, nil)
			defer tr.Stop()
			tr.hooks.update(task.Video.Key, func(s *videoSubscription) { s.Secret = "key2" })
			tr.ExpireRecovery()
			awaitRecoveryWorkerExit(t, tr)
			got, _ := store.Get(task.ID)
			if mode != "failed" && (!got.Video.Dormant || got.Request != nil || got.Credential == "") {
				t.Fatal(got.Status, got.Video)
			}
			if mode == "expired" {
				tr.now = func() time.Time { return task.CreatedAt.Add(48 * time.Hour) }
				tr.ExpireRecovery()
				awaitRecoveryWorkerExit(t, tr)
				tr.ExpireRecovery()
				awaitRecoveryWorkerExit(t, tr)
				got, _ = store.Get(task.ID)
				if calls.Load() != 1 || got.ErrorCode != "recovery_expired" || got.Credential != "" {
					t.Fatal(calls.Load(), got.Status, got.Video)
				}
				return
			}
			e := videoEvent{ID: "evt", ClientID: task.ID, ProviderID: "task_2", Event: "video.succeeded", Status: "completed"}
			if signedVideo(tr, "key2", e, now).Code != 204 {
				t.Fatal("late callback")
			}
			awaitRecoveryWorkerExit(t, tr)
			got, _ = store.Get(task.ID)
			if !got.Video.Inbox.Late {
				t.Fatal("late notification missing")
			}
			if mode == "failed" {
				if got.Status != StatusFailed || calls.Load() != 0 || got.Usage != nil {
					t.Fatal("reopened a failed task")
				}
			} else if got.Status != StatusSucceeded || calls.Load() != 1 {
				t.Fatal(got.Status, calls.Load())
			}
		})
	}
}
