package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHappyWanPollStoresTotalForCallbackRetries(t *testing.T) {
	const logs = `{"success":true,"data":[
  {"type":2,"model_name":"jm-happywan-480p","other":"{\"task_id\":\"task_other\",\"usage_facts\":{\"video_seconds\":51}}"},
  {"type":2,"model_name":"jm-happywan-480p","other":"{\"task_id\":\"task_match\",\"usage_facts\":{\"video_seconds\":\"8.010123\"}}"}
 ]}`
	dir := t.TempDir()
	store, err := NewDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	schema := testSchema()
	schema.Upstream.Query.Path = "/v1/videos/{task_id}"
	schema.Response.Status = "status"
	schema.Response.Usage = UsageSpec{Quantity: "video.duration", Unit: UnitSecond, FallbackParameter: "duration"}
	task := &Task{ID: "mtask_test", UpstreamTaskID: "task_match", UserID: "2", KeyID: "2", Status: StatusProcessing, CreatedAt: time.Now(), Model: "happywan-480p", Schema: schema, SchemaID: schema.ID, UpstreamURL: happyWanProvider, Credential: "test", Parameters: map[string]any{"duration": float64(4)}}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	lookups := 0
	client := &http.Client{Transport: creativeFetch(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("unexpected provider request")
		}
		var body string
		switch req.URL.String() {
		case happyWanProvider + "/v1/videos/task_match":
			body = `{"status":"completed"}`
		case happyWanProvider + "/api/log/token":
			lookups++
			body = logs
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	tracker := NewTracker(store, nil, client, nil)
	defer tracker.Stop()
	tracker.trackLoop(task.ID)
	restored, err := NewDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	saved, ok := restored.Get(task.ID)
	if !ok || saved.Status != StatusSucceeded || saved.Usage == nil || saved.Usage.Quantity != 4 || saved.Usage.VideoTotalSeconds != 8.010123 {
		t.Fatalf("missing saved usage for %s", task.ID)
	}
	for i := 0; i < 2; i++ {
		raw, err := BuildCallbackPayload(saved)
		if err != nil {
			t.Fatal(err)
		}
		var event struct {
			Usage Usage `json:"usage"`
		}
		if err := json.Unmarshal(raw, &event); err != nil || event.Usage != *saved.Usage {
			t.Fatalf("usage changed on retry: %+v %v", event, err)
		}
	}
	if lookups != 1 {
		t.Fatalf("lookups=%d", lookups)
	}
}

func TestHappyWanFallsBackToGeneration(t *testing.T) {
	const valid = `{"success":true,"data":[{"type":2,"model_name":"jm-happywan-480p","other":"{\"task_id\":\"task_match\",\"usage_facts\":{\"video_seconds\":8.01}}"}]}`
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing", 200, `{"success":true,"data":[]}`},
		{"wrong task", 200, strings.Replace(valid, "task_match", "task_match_extra", 1)},
		{"wrong model", 200, strings.Replace(valid, "480p", "720p", 1)},
		{"refund", 200, strings.Replace(valid, `"type":2`, `"type":5`, 1)},
		{"invalid", 200, strings.Replace(valid, "8.01", "-1", 1)},
		{"error", 200, strings.Replace(valid, "true", "false", 1)},
		{"unavailable", 503, valid}, {"bad JSON", 200, "{"}, {"redirect", 302, valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: creativeFetch(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != happyWanProvider+"/api/log/token" {
					t.Fatal("followed redirect")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			tracker := NewTracker(NewMemoryStore(nil), nil, client, nil)
			defer tracker.Stop()
			task := &Task{Model: "happywan-480p", UpstreamURL: happyWanProvider, Credential: "test", UpstreamTaskID: "task_match"}
			got := tracker.happyWanUsage(task, &Usage{Unit: UnitSecond, Quantity: 4})
			if got.Quantity != 4 || got.VideoTotalSeconds != 0 {
				t.Fatalf("fallback=%+v", got)
			}
		})
	}
}

func TestHappyWanSkipsUnrelatedTasks(t *testing.T) {
	client := &http.Client{Transport: creativeFetch(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected lookup"); return nil, nil })}
	tracker := NewTracker(NewMemoryStore(nil), nil, client, nil)
	defer tracker.Stop()
	for _, task := range []*Task{
		{Model: "other", UpstreamURL: happyWanProvider, Credential: "test", UpstreamTaskID: "task_match"},
		{Model: "happywan-480p", UpstreamURL: happyWanProvider + ".invalid", Credential: "test", UpstreamTaskID: "task_match"},
		{Model: "happywan-480p", UpstreamURL: happyWanProvider, Credential: "test"},
	} {
		tracker.happyWanUsage(task, &Usage{Unit: UnitSecond, Quantity: 4})
	}
}
