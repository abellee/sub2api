package relay

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestMediaReservationSurvivesPersistenceDuplicateAndCallback(t *testing.T) {
	fx := newFixture(t)
	submit := func(id, account string) *httptest.ResponseRecorder {
		r := signedRequest(t, "POST", "/relay/mj-proxy-v1/x", []byte(`{"prompt":"a","generationConfig":{"candidateCount":3}}`), map[string]string{
			HeaderUpstreamURL: fx.upstreamURL, HeaderIdempotencyKey: "same", HeaderUserID: "2", HeaderReservationID: id, "X-Media-Monitor-Attempt": id + "-monitor", HeaderAccountID: account,
		})
		w := httptest.NewRecorder()
		fx.mux.ServeHTTP(w, r)
		return w
	}
	first := submit("original-hold", "1159")
	if first.Code != 202 || first.Header().Get(HeaderReservationID) != "original-hold" {
		t.Fatal(first.Code, first.Body.String())
	}
	duplicate := submit("retry-hold", "344")
	if duplicate.Code != 202 || duplicate.Header().Get(HeaderReservationID) != "original-hold" {
		t.Fatal("duplicate changed the original hold")
	}
	var accepted struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
	}
	query := func(user, format string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := signedRequest(t, "GET", "/relay/tasks/"+accepted.TaskID+format, nil, map[string]string{HeaderUserID: user})
		fx.mux.ServeHTTP(w, req)
		return w
	}
	for _, w := range []*httptest.ResponseRecorder{first, duplicate, query("2", ""), query("2", "?response_format=state"), query("2", "?response_format=error_context")} {
		if w.Header().Get(HeaderAccountID) != "1159" || bytes.Contains(w.Body.Bytes(), []byte(`"account_id"`)) {
			t.Fatalf("expected original account only in private header, got %d %v", w.Code, w.Header().Get(HeaderAccountID))
		}
	}
	if w := query("3", ""); w.Code != 404 || w.Header().Get(HeaderAccountID) != "" {
		t.Fatal("ownership check must precede account disclosure")
	}
	task, ok := fx.handler.store.Get(accepted.TaskID)
	if !ok {
		t.Fatal("missing task")
	}
	encoded, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	var restored Task
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	restored.Status = StatusFailed
	restored.ResponseStatus = 503
	payload, err := BuildCallbackPayload(&restored)
	if err != nil {
		t.Fatal(err)
	}
	var callback map[string]any
	if err := json.Unmarshal(payload, &callback); err != nil {
		t.Fatal(err)
	}
	if params, ok := callback["parameters"].(map[string]any); !ok || params["n"] != float64(3) {
		t.Fatal("callback lost requested image count")
	}
	if callback["account_id"] != float64(1159) || callback["legacy_account_fingerprint"] != nil {
		t.Fatal("duplicate or restart changed the upstream account")
	}
	if callback["monitor_attempt"] != "original-hold-monitor" || callback["response_status"] != float64(503) {
		t.Fatal("missing group error outcome")
	}
	if callback["reservation_id"] != "original-hold" {
		t.Fatal("callback lost saved hold")
	}
	public, ok := fx.handler.store.PublicTask(accepted.TaskID)
	if !ok || public.AccountID != 0 || public.ReservationID != "" || public.MonitorAttempt != "" {
		t.Fatal("internal hold leaked to public task")
	}
}

func TestLegacyMediaCallbackUsesPrivateAccountFingerprint(t *testing.T) {
	task := &Task{ID: "mtask_legacy", Status: StatusSucceeded, UpstreamURL: "https://provider.example", Credential: "fixture-key"}
	b, err := BuildCallbackPayload(task)
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(b, &event); err != nil {
		t.Fatal(err)
	}
	if event["legacy_account_fingerprint"] != "7f4747a7e099d3e8cb76200c300a5db7eca58de23067438bb3e995404c36f337" || event["credential"] != nil || event["account_id"] != nil {
		t.Fatal("legacy callback did not identify the original account privately")
	}
}
