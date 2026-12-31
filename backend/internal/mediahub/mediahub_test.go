package mediahub

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSignatureMirrorRoundTrip(t *testing.T) {
	// 与 mediad/internal/signature 相同算法:同一输入必须产生同一签名。
	secret, ts, body := "shared", "1700000000", []byte(`{"a":1}`)
	sig := Sign(secret, ts, "POST", "/relay/mj", body)
	if err := Verify(secret, ts, "POST", "/relay/mj", body, sig, time.Unix(1700000000, 0)); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestForwardSignsAndParsesUsage(t *testing.T) {
	var gotSig, gotTS, gotUser, gotCred, gotUpstream string
	var gotPath string
	var gotBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get(HeaderSignature)
		gotTS = r.Header.Get(HeaderTimestamp)
		gotUser = r.Header.Get(HeaderUserID)
		gotCred = r.Header.Get(HeaderCredential)
		gotUpstream = r.Header.Get(HeaderUpstreamURL)
		if r.Header.Get("X-Media-Creative-Operation") != "operation-02" {
			t.Error("missing creative operation")
		}
		if r.Header.Get("X-Media-Creative-References") != `{"abcd":{"mime":"image/png","size":123}}` {
			t.Error("missing creative reference metadata")
		}
		if r.Header.Get(HeaderReservationID) != "reservation-2" {
			t.Error("missing reservation header")
		}
		if r.Header.Get("X-Media-Inbound-Endpoint") != "/v1/images/generations/async" {
			t.Error("missing inbound path")
		}
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set(HeaderUsage, `{"quantity":4,"unit":"image"}`)
		_, _ = w.Write([]byte(`{"data":[{"url":"x"}]}`))
	}))
	t.Cleanup(upstream.Close)

	resp, err := Forward(context.Background(), nil, ForwardInput{
		MediadBaseURL:   upstream.URL,
		RelaySecret:     "shared",
		SchemaID:        "mj-proxy-v1",
		UpstreamURL:     "https://relay.example.com",
		Credential:      "sk-acc",
		ClientPath:      "v1/images/generations",
		InboundEndpoint: "/v1/images/generations/async",
		Body:            []byte(`{"model":"mj-v8.2","prompt":"p"}`),
		ContentType:     "application/json",
		UpstreamModel:   "mj-v8.2",
		UserID:          42,
		KeyID:           7,
		GroupID:         3,
		ReservationID:   "reservation-2",

		CreativeOperation:  "operation-02",
		CreativeReferences: map[string]CreativeReference{"abcd": {MIME: "image/png", Size: 123}},
	})
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if gotPath != "/relay/mj-proxy-v1/v1/images/generations" {
		t.Fatalf("path = %q", gotPath)
	}
	if err := Verify("shared", gotTS, "POST", gotPath, gotBody, gotSig, time.Now()); err != nil {
		t.Fatalf("mediad-side signature verification failed: %v", err)
	}
	if gotUser != "42" || gotCred != "sk-acc" || gotUpstream != "https://relay.example.com" {
		t.Fatalf("identity headers = %q %q %q", gotUser, gotCred, gotUpstream)
	}
	if resp.Usage == nil || resp.Usage.Quantity != 4 || resp.Usage.Unit != UnitImage {
		t.Fatalf("usage = %+v", resp.Usage)
	}
}

func TestSettleServerVerifiesAndDedups(t *testing.T) {
	var settled []SettleRequest
	sink := sinkFunc(func(req SettleRequest) error {
		settled = append(settled, req)
		return nil
	})
	srv := NewSettleServer(func() string { return "cb-secret" }, sink, time.Minute)

	callbackBody := []byte(`{"event":"task.completed","task_id":"mtask_1","account_id":1159,"inbound_endpoint":"/v1/images/edits/async","upstream_endpoint":"/provider/v1/images/edits","user_id":"42","key_id":"7","group_id":"3","model":"mj-v8.2","status":"succeeded","created_at":"2026-11-08T10:00:00.125Z","completed_at":"2026-11-08T10:00:12.875Z","usage":{"quantity":4,"unit":"image"}}`)
	callbackBody = []byte(strings.Replace(string(callbackBody), `"task_id":"mtask_1"`, `"task_id":"mtask_1","reservation_id":"reservation-2"`, 1))
	post := func(sig string) *httptest.ResponseRecorder {
		ts := fmt.Sprintf("%d", time.Now().Unix())
		req := httptest.NewRequest("POST", "/internal/media/settle", strings.NewReader(string(callbackBody)))
		req.Header.Set(HeaderTimestamp, ts)
		req.Header.Set(HeaderSignature, sig)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}
	goodSig := Sign("cb-secret", fmt.Sprintf("%d", time.Now().Unix()), "POST", "/internal/media/settle", callbackBody)

	rec := post(goodSig)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"settled":true`) {
		t.Fatalf("first callback = %d %s", rec.Code, rec.Body.String())
	}
	if len(settled) != 1 || settled[0].RequestID != "media_task_settle:mtask_1" || settled[0].UserID != 42 || settled[0].AccountID != 1159 {
		t.Fatalf("settled = %+v", settled)
	}
	if settled[0].InboundEndpoint != "/v1/images/edits/async" || settled[0].UpstreamEndpoint != "/provider/v1/images/edits" {
		t.Fatal("callback lost endpoint")
	}
	if settled[0].Duration != 12750*time.Millisecond {
		t.Fatalf("callback duration = %v", settled[0].Duration)
	}
	if settled[0].ReservationID != "reservation-2" {
		t.Fatal("callback lost reservation")
	}

	// 重复回调:不重复结算,返回 already_settled。
	rec = post(goodSig)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"already_settled":true`) {
		t.Fatalf("dup callback = %d %s", rec.Code, rec.Body.String())
	}
	if len(settled) != 1 {
		t.Fatalf("dup settle executed: %+v", settled)
	}

	// 坏签名 → 401。
	rec = post("sha256=bad")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature = %d", rec.Code)
	}
}

func TestSettleServerArchiveNeverCharges(t *testing.T) {
	srv := NewSettleServer(func() string { return "test" }, sinkFunc(func(SettleRequest) error { t.Fatal("upload invoked billing"); return nil }), time.Hour)
	var calls int
	srv.VideoArchive = func(ctx context.Context, in VideoArchiveRequest) (any, error) {
		calls++
		if in.UserID != 2 || in.FileID != "f0000" || in.Size != 9 || in.Action != "begin" {
			t.Fatal(in)
		}
		return map[string]string{"id": "ticket"}, nil
	}
	body := `{"event":"video.archive","action":"begin","task_id":"mtask_2","file_id":"f0000","size":9,"user_id":"2","content_type":"video/mp4"}`
	for _, valid := range []bool{false, true} {
		ts := fmt.Sprint(time.Now().Unix())
		r := httptest.NewRequest("POST", "/settle", strings.NewReader(body))
		r.Header.Set(HeaderTimestamp, ts)
		if valid {
			r.Header.Set(HeaderSignature, Sign("test", ts, "POST", "/settle", []byte(body)))
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if valid && (w.Code != 200 || !strings.Contains(w.Body.String(), "ticket")) || !valid && w.Code != 401 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestSettleServerManualSuccessAfterFailure(t *testing.T) {
	var calls []SettleRequest
	srv := NewSettleServer(func() string { return "test" }, sinkFunc(func(r SettleRequest) error { calls = append(calls, r); return nil }), time.Hour)
	post := func(status string, manual bool) {
		body := fmt.Sprintf(`{"task_id":"mtask_late","user_id":"2","status":%q,"manual":%t}`, status, manual)
		ts := fmt.Sprint(time.Now().Unix())
		r := httptest.NewRequest("POST", "/settle", strings.NewReader(body))
		r.Header.Set(HeaderTimestamp, ts)
		r.Header.Set(HeaderSignature, Sign("test", ts, "POST", "/settle", []byte(body)))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	post("failed", false)
	post("failed", false)
	post("succeeded", false)
	post("succeeded", true)
	post("succeeded", true)
	post("failed", false)
	if len(calls) != 2 || calls[0].Status != "failed" || !calls[1].Manual || calls[1].Status != "succeeded" || calls[1].RequestID != "media_task_settle:mtask_late" {
		t.Fatalf("unexpected settlements: %+v", calls)
	}
}

func TestSettleServerPermanentAndTransientErrors(t *testing.T) {
	for reason, want := range map[string]int{"owner": 422, "originalGroup": 422, "billing": 500, "register": 500} {
		srv := NewSettleServer(func() string { return "test" }, sinkFunc(func(r SettleRequest) error {
			if r.GroupID != 170 || !r.Manual {
				t.Fatal("original settlement group or manual flag lost")
			}
			return &SettlementFailure{Reason: reason, Err: fmt.Errorf("private detail")}
		}), time.Hour)
		body := `{"task_id":"mtask_moved","user_id":"2","group_id":"170","status":"succeeded","manual":true}`
		ts := fmt.Sprint(time.Now().Unix())
		r := httptest.NewRequest("POST", "/settle", strings.NewReader(body))
		r.Header.Set(HeaderTimestamp, ts)
		r.Header.Set(HeaderSignature, Sign("test", ts, "POST", "/settle", []byte(body)))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Body.String(), `"reason":"`+reason+`"`) || strings.Contains(w.Body.String(), "private") {
			t.Fatal(reason, w.Code, w.Body.String())
		}
	}
}

func TestSettleServerDisabledWithoutSecret(t *testing.T) {
	srv := NewSettleServer(func() string { return "" }, NoopSink{}, 0)
	req := httptest.NewRequest("POST", "/internal/media/settle", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled = %d", rec.Code)
	}
}

func TestBindingStorePersistence(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/bindings.json"

	s, err := NewBindingStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := s.Put(Binding{GroupID: 3, SchemaID: "mj-proxy-v1", Enabled: true}); err != nil {
		t.Fatalf("put: %v", err)
	}

	// 重新打开验证持久化。
	s2, err := NewBindingStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	b, ok := s2.Get(3)
	if !ok || !b.Enabled || b.SchemaID != "mj-proxy-v1" {
		t.Fatalf("binding after reopen = %+v ok=%v", b, ok)
	}
	if _, err := s2.Delete(3); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted, _ := s2.Delete(3); deleted {
		t.Fatal("second delete should report false")
	}
	if _, ok := s2.Get(3); ok {
		t.Fatal("binding should be gone")
	}
}

type sinkFunc func(SettleRequest) error

func (f sinkFunc) Settle(req SettleRequest) error { return f(req) }
