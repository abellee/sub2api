package relay

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientLookupFallbackAndConflicts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		body     string
		wantErr  error
		fallback bool
	}{
		{"found", 200, `{"id":"platform","status":"completed"}`, nil, false},
		{"missing", 400, `{"code":"task_not_exist"}`, nil, true},
		{"missing nested", 400, `{"error":{"code":"task_not_exist"}}`, nil, true},
		{"not found", 404, `{}`, nil, true},
		{"unknown", 200, `{"id":"platform","submission_status":"submit_unknown"}`, nil, true},
		{"unrelated 400", 400, `{"code":"bad_parameter"}`, errReviewLookup, false},
		{"client mismatch", 200, `{"client_task_id":"other","status":"completed"}`, errReviewLookup, false},
		{"provider mismatch", 200, `{"id":"other","status":"completed"}`, errReviewLookup, false},
		{"conflict", 409, `{}`, errReviewLookup, false},
		{"expired", 410, `{}`, errReviewLookup, false},
		{"failed", 200, `{"status":"failed"}`, errSubmissionFailed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gets atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" {
					t.Error("changed request method or account")
				}
				if gets.Add(1) == 1 {
					if r.URL.Path != "/v1/videos/mtask_2" {
						t.Error(r.URL.Path)
					}
					w.WriteHeader(tc.code)
					io.WriteString(w, tc.body)
					return
				}
				if r.URL.Path != "/v1/videos/platform" {
					t.Error(r.URL.Path)
				}
				io.WriteString(w, `{"id":"platform","client_task_id":"mtask_2","status":"completed"}`)
			}))
			defer up.Close()
			tr := NewTracker(NewMemoryStore(nil), nil, up.Client(), nil)
			defer tr.Stop()
			task := &Task{ID: "mtask_2", UserID: "2", KeyID: "2", UpstreamTaskID: "platform", UpstreamURL: up.URL, Credential: "test", QueryByTaskID: true}
			status, _, release, err := tr.pollOnce(task, lookupTestSchema())
			defer release()
			wantGets := int32(1)
			if tc.fallback {
				wantGets++
			}
			if err != tc.wantErr || (err == nil && status != "completed") || gets.Load() != wantGets {
				t.Fatal(status, err, gets.Load())
			}
		})
	}
}

func TestUnknownSubmissionKeepsDeadlineAndPrivateHistory(t *testing.T) {
	var gets atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("resubmitted")
		}
		w.Header().Set("X-Private", "private-header")
		if gets.Add(1) == 1 {
			io.WriteString(w, `{"id":"platform","client_task_id":"mtask_2","submission_status":"submit_unknown","status":"unknown","error":"private-body"}`)
			return
		}
		if r.URL.Path != "/v1/videos/platform" {
			t.Error(r.URL.Path)
		}
		w.WriteHeader(400)
		io.WriteString(w, `{"code":"task_not_exist"}`)
	}))
	defer up.Close()
	root := t.TempDir()
	store, err := NewDiskStore(root)
	if err != nil {
		t.Fatal(err)
	}
	s := lookupTestSchema()
	old := time.Now().Add(-2 * time.Hour)
	task := &Task{ID: "mtask_2", UserID: "2", KeyID: "2", AccountID: 2, Schema: s, SchemaID: s.ID, Status: StatusProcessing, CreatedAt: old, PollStartedAt: old, QueryByTaskID: true, UpstreamURL: up.URL, Credential: "private-key"}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	tr := NewTracker(store, nil, up.Client(), nil)
	defer tr.Stop()
	tr.ResumeAll()
	awaitRecoveryWorkerExit(t, tr)
	got, _ := store.Get(task.ID)
	if got.Status != StatusRecoveryRequired || !got.autoQuery() || !got.PollStartedAt.Equal(old) || got.UpstreamTaskID != "platform" || gets.Load() != 2 {
		t.Fatal(got.Status, got.ErrorCode, got.UpstreamTaskID, got.PollStartedAt, gets.Load())
	}
	if ids, err := store.ExpireRecovery(time.Now().Add(time.Hour), "", nil); err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "lookup-errors", task.ID+".jsonl"))
	if err != nil || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte(up.URL)) {
		t.Fatal(err, string(raw))
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatal(lines)
	}
	for n, outcome := range []string{"submit_unknown", "task_not_exist"} {
		var line map[string]any
		if json.Unmarshal([]byte(lines[n]), &line) != nil || line["outcome"] != outcome || line["query_id"] != []string{task.ID, "platform"}[n] || line["http_status"] != []float64{200, 400}[n] {
			t.Fatal(lines[n])
		}
	}
	raw, err = os.ReadFile(filepath.Join(root, "expired-tasks", task.ID+".json"))
	if err != nil || !bytes.Contains(raw, []byte(`"upstream_task_id":"platform"`)) || bytes.Contains(raw, []byte("private-")) {
		t.Fatal(err, string(raw))
	}
}

func TestSubmissionDNSFailureBeforeAndAfterConnection(t *testing.T) {
	for _, connected := range []bool{false, true} {
		var calls atomic.Int32
		client := &http.Client{Transport: creativeFetch(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			if connected {
				httptrace.ContextClientTrace(r.Context()).GotConn(httptrace.GotConnInfo{})
			}
			return nil, &net.DNSError{Name: "provider.invalid", Err: "timeout", IsTimeout: true}
		})}
		store := NewMemoryStore(nil)
		tr := NewTracker(store, nil, client, nil)
		s := lookupTestSchema()
		task := &Task{ID: "mtask_2", UserID: "2", KeyID: "2", Schema: s, SchemaID: s.ID, Status: StatusQueued, CreatedAt: time.Now(), QueryByTaskID: true, Request: &UpstreamRequest{Method: "POST", URL: "https://provider.invalid/v1/videos", Body: []byte("{}")}}
		if err := store.Create(task); err != nil {
			t.Fatal(err)
		}
		tr.submit(task, s)
		tr.Stop()
		got, _ := store.Get(task.ID)
		if calls.Load() != 1 || got.Usage != nil {
			t.Fatal(calls.Load(), got.Usage)
		}
		if connected {
			if got.Status != StatusProcessing {
				t.Fatal(got.Status)
			}
		} else if got.Status != StatusFailed || got.ErrorCode != "upstream_dns_failed" {
			t.Fatal(got.Status, got.ErrorCode)
		}
	}
}

func TestUnknownReceiptThenLateVideoOnOriginalAccount(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("changed upstream account")
		}
		switch calls.Add(1) {
		case 1:
			if r.Method != "GET" || r.URL.Path != "/v1/videos/mtask_2" {
				t.Error(r.Method, r.URL.Path)
			}
			io.WriteString(w, `{"client_task_id":"mtask_2","id":"platform","submission_status":"submit_unknown","status":"unknown"}`)
		case 2:
			if r.Method != "GET" || r.URL.Path != "/v1/videos/platform" {
				t.Error(r.Method, r.URL.Path)
			}
			io.WriteString(w, `{"id":"platform","status":"completed","url":"https://example.test/video.mp4"}`)
		default:
			t.Error("unexpected request")
			w.WriteHeader(409)
		}
	}))
	defer up.Close()
	store := NewMemoryStore(nil)
	s := lookupTestSchema()
	task := &Task{ID: "mtask_2", UserID: "2", KeyID: "2", Status: StatusSubmitting, CreatedAt: time.Now(), QueryByTaskID: true, Schema: s, SchemaID: s.ID, UpstreamURL: up.URL, Credential: "test"}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	tr := NewTracker(store, nil, up.Client(), nil)
	defer tr.Stop()
	tr.ResumeAll()
	awaitRecoveryWorkerExit(t, tr)
	got, _ := store.Get(task.ID)
	if got.Status != StatusSucceeded || got.UpstreamTaskID != "platform" || got.Usage == nil || calls.Load() != 2 {
		t.Fatal(got.Status, got.UpstreamTaskID, got.Usage, calls.Load())
	}
}
