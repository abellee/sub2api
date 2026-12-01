package relay

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestMediaReservationSurvivesPersistenceDuplicateAndCallback(t *testing.T) {
	fx := newFixture(t)
	submit := func(id string) *httptest.ResponseRecorder {
		r := signedRequest(t, "POST", "/relay/mj-proxy-v1/x", []byte(`{"prompt":"a"}`), map[string]string{
			HeaderUpstreamURL: fx.upstreamURL, HeaderIdempotencyKey: "same", HeaderUserID: "2", HeaderReservationID: id,
		})
		w := httptest.NewRecorder()
		fx.mux.ServeHTTP(w, r)
		return w
	}
	first := submit("original-hold")
	if first.Code != 202 || first.Header().Get(HeaderReservationID) != "original-hold" {
		t.Fatal(first.Code, first.Body.String())
	}
	duplicate := submit("retry-hold")
	if duplicate.Code != 202 || duplicate.Header().Get(HeaderReservationID) != "original-hold" {
		t.Fatal("duplicate changed the original hold")
	}
	var accepted struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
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
	payload, err := BuildCallbackPayload(&restored)
	if err != nil {
		t.Fatal(err)
	}
	var callback map[string]any
	if err := json.Unmarshal(payload, &callback); err != nil {
		t.Fatal(err)
	}
	if callback["reservation_id"] != "original-hold" {
		t.Fatal("callback lost saved hold")
	}
	public, ok := fx.handler.store.PublicTask(accepted.TaskID)
	if !ok || public.ReservationID != "" {
		t.Fatal("internal hold leaked to public task")
	}
}
