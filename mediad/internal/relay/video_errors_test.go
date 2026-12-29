package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAdminVideoErrorsKeepSubmissionAndLatestQuery(t *testing.T) {
	root := t.TempDir()
	store, err := NewDiskStore(root)
	if err != nil {
		t.Fatal(err)
	}
	task := testVideo(time.Now())
	task.Status, task.ResponseStatus = StatusRecoveryRequired, 502
	task.UpstreamTaskID, task.ErrorMessage = "task_2", "poll_timeout"
	task.Video.Unknown, task.Video.Dormant = true, true
	task.PrivateCause = "private-cause"
	record := func(phase string, status int, body string) {
		t.Helper()
		resp := &http.Response{StatusCode: status, Header: http.Header{"Set-Cookie": {"private-header"}}}
		if _, err := store.recordUpstreamError(task, phase, resp, strings.NewReader(body), nil); err != nil {
			t.Fatal(err)
		}
	}
	record("create", 502, `{"code":"plugin_submit_response_failed","message":"Submission not confirmed test-key https://internal.test/?token=secret","data":"private-field"}`)
	record("query", 503, `{"message":"obsolete"}`)
	record("query", 200, `{"status":"unknown","error":{"code":"submit_unknown","message":"Do not resubmit."}}`)
	if task.CreateErrorArchive == "" || task.CreateErrorArchive == task.ErrorArchive {
		t.Fatal("query replaced the submission error")
	}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewDiskStore(root)
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTracker(reopened, nil, nil, nil)
	defer tr.Stop()
	mux := http.NewServeMux()
	NewManagementHandler(nil, reopened, tr, "admin").Register(mux)
	for _, legacy := range []bool{false, true} {
		if legacy {
			task.CreateErrorArchive = ""
			if err := reopened.Update(task); err != nil {
				t.Fatal(err)
			}
		}
		for _, path := range []string{"/management/shouling?q=mtask_2", "/management/tasks/issues?q=task_2"} {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("Authorization", "Bearer admin")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			var response struct{ Tasks []videoRow }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Tasks) != 1 {
				t.Fatal(w.Code, w.Body.String())
			}
			got := response.Tasks[0].UpstreamErrors
			if len(got) != 2 || got[0].HTTPStatus != 502 || got[0].Phase != "create" || got[0].Code != "plugin_submit_response_failed" || !strings.Contains(got[0].Message, "Submission not confirmed") || got[1] != (videoError{Phase: "query", HTTPStatus: 200, Code: "submit_unknown", Message: "Do not resubmit."}) {
				t.Fatal(path, legacy, got)
			}
			for _, secret := range []string{"test-key", "private-", "internal.test", "obsolete", "secret", "response-"} {
				if strings.Contains(w.Body.String(), secret) {
					t.Fatal("unexpected data", secret)
				}
			}
		}
	}
	other := *task
	other.UserID = "different-owner"
	if len(reopened.videoErrors(&other)) != 0 {
		t.Fatal("read another owner's archive")
	}
	task.Status = StatusSucceeded
	if len(reopened.videoErrors(task)) != 0 {
		t.Fatal("stale failure on a completed task")
	}
}

func TestAdminVideoCallbackErrorIsPrivate(t *testing.T) {
	store := NewMemoryStore(nil)
	task := testVideo(time.Now())
	task.Status = StatusFailed
	task.CallbackState = CallbackConfirmed
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	tr := NewTracker(store, nil, nil, nil)
	defer tr.Stop()
	if err := tr.hooks.update(task.Video.Key, func(s *videoSubscription) { s.Secret = "hook-secret" }); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"event_id":"evt","event":"video.failed","status":"failed","task_id":"task_2","client_task_id":"mtask_2","error":{"code":"video_generation_failed","message":"素材未通过审核，请更换素材后重试 Bearer private-key"},"prompt":"hidden"}`)
	if w := signedVideoBody(tr, "hook-secret", "evt", body, time.Now()); w.Code != 204 {
		t.Fatal(w.Code)
	}
	saved, _ := store.Get(task.ID)
	got := store.videoErrors(saved)
	if len(got) != 1 || got[0].Phase != "callback" || got[0].Code != "video_generation_failed" || got[0].Message != "素材未通过审核，请更换素材后重试 [redacted]" {
		t.Fatal(got)
	}
	public, _ := store.PublicTask(task.ID)
	view, _ := json.Marshal(public)
	cb, _ := BuildCallbackPayload(saved)
	for _, raw := range [][]byte{view, cb, tr.noticePayload(saved, taskNotice{Stage: "failed"})} {
		if strings.Contains(string(raw), "素材") || strings.Contains(string(raw), "video_generation_failed") {
			t.Fatal("admin-only error leaked")
		}
	}
}

func TestAdminVideoErrorFormats(t *testing.T) {
	task := testVideo(time.Now())
	got := parseVideoError(task, "query", 200, []byte(`{"status":"failed","error":{"code":"video_generation_failed","message":"素材未通过审核，请更换素材后重试"}}`))
	if got == nil || got.Code != "video_generation_failed" || got.Message != "素材未通过审核，请更换素材后重试" {
		t.Fatal(got)
	}
	got = parseVideoError(task, "create", 400, []byte(`{"code":1024,"message":"bad input api_key=private"}`))
	if got == nil || got.Code != "1024" || strings.Contains(got.Message, "private") {
		t.Fatal(got)
	}
	got = parseVideoError(task, "query", 502, []byte("<html>internal</html>"))
	if got == nil || got.Message != "" || got.HTTPStatus != 502 {
		t.Fatal(got)
	}
	got = parseVideoError(task, "query", 200, []byte(`{"error":"`+strings.Repeat("错", 600)+`"}`))
	if got == nil || !utf8.ValidString(got.Message) || !strings.HasSuffix(got.Message, "…") || utf8.RuneCountInString(got.Message) > 512 {
		t.Fatal("unbounded or broken UTF-8 message")
	}
}
