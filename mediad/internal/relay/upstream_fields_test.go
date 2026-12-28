package relay

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mediad/internal/config"
)

func lookupTestSchema() *Schema {
	s := testSchema()
	s.Upstream.Create.Path = "/v1/videos"
	s.Upstream.Query.Path = "/v1/videos/{task_id}"
	s.Request.BodyMode = "passthrough"
	s.Response.TaskID = "id"
	s.Response.Status = "status"
	s.Response.Result = map[string]string{"files": "url"}
	s.Response.Usage.Unit = UnitSecond
	return s
}

func TestUpstreamFieldMatchingAndTypes(t *testing.T) {
	s := lookupTestSchema()
	s.Request.BodyMode = "mapped"
	fields := config.DefaultSettings(config.Config{}).UpstreamFields
	host := fields[0].Domain
	fields = append(fields,
		config.UpstreamField{Domain: host, Field: "client_task_id", Type: "string", Value: "general", Enabled: true},
		config.UpstreamField{Domain: host, Field: "process_mode", Type: "boolean", Value: "false", Enabled: true},
		config.UpstreamField{Domain: host, Field: "quality", Type: "number", Value: "2.5", Enabled: true},
		config.UpstreamField{Domain: host, Field: "actual_model", Type: "variable", Value: "{model}", Enabled: true},
		config.UpstreamField{Domain: host, Field: "disabled", Type: "string", Value: "ignored"},
	)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("prompt", "ocean")
	form.Close()
	in := AssembleInput{Schema: s, UpstreamURL: "https://SHOULINGAI.du4s.com:443/", Model: "real", TaskID: "mtask_2", Fields: fields, Body: body.Bytes(), ContentType: form.FormDataContentType()}
	assemble := func() (*UpstreamRequest, map[string]any) {
		req, err := Assemble(in)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err = json.Unmarshal(req.Body, &payload); err != nil {
			t.Fatal(err)
		}
		return req, payload
	}
	req, m := assemble()
	if !req.queryByTaskID || m["prompt"] != "ocean" || m["process_mode"] != false || m["quality"] != 2.5 || m["actual_model"] != "real" || m["client_task_id"] != "mtask_2" || m["disabled"] != nil {
		t.Fatal(m)
	}
	s.Upstream.Create.Path = "/v1/videos/generations"
	req, m = assemble()
	if req.queryByTaskID || m["client_task_id"] != "general" {
		t.Fatal(m)
	}
	s.Upstream.Create.Path = "/v1/videos"
	for _, domain := range []string{"du4s.com", "other.du4s.com", "sub." + host, host + ".other.com"} {
		in.UpstreamURL = "https://" + domain
		req, m = assemble()
		if req.queryByTaskID || m["client_task_id"] != nil || m["process_mode"] != "relaxed" {
			t.Fatal(m)
		}
	}
}

func TestStreamLostReceiptKeepsClientIDFirstAfterFindingProviderID(t *testing.T) {
	var posts, gets atomic.Int32
	var submitted atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong account")
		}
		if r.Method == "POST" {
			posts.Add(1)
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			id, _ := payload["client_task_id"].(string)
			submitted.Store(id)
			if !strings.HasPrefix(id, "mtask_") || payload["model"] != "actual" || payload["watermark"] != false {
				t.Errorf("payload %v", payload)
			}
			w.WriteHeader(503)
			return
		}
		n := gets.Add(1)
		want, _ := submitted.Load().(string)
		if r.URL.Path != "/v1/videos/"+want || r.Method != "GET" {
			t.Errorf("wrong query %s %s", r.Method, r.URL.Path)
		}
		if n == 1 {
			io.WriteString(w, `{"task_id":"provider123","status":"queued"}`)
			return
		}
		io.WriteString(w, `{"id":"provider123","status":"completed","url":"https://example.test/video.mp4"}`)
	}))
	defer up.Close()
	store, err := NewDiskStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.OpenSettings(filepath.Join(t.TempDir(), "settings.json"), config.Config{PersistCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	reg := NewSchemaRegistry(nil)
	schema := lookupTestSchema()
	if err = reg.Put(schema); err != nil {
		t.Fatal(err)
	}
	tracker := NewTracker(store, reg.Get, up.Client(), nil)
	defer tracker.Stop()
	mux := http.NewServeMux()
	mgmt := NewManagementHandler(reg, store, tracker, "test")
	mgmt.Settings = settings
	mgmt.Register(mux)
	NewRelayHandler(reg, store, tracker, relaySecret, nil).Register(mux)
	setRecoveryPoll(t, mgmt, `{"upstream_fields":[{"domain":"127.0.0.1","path":"/v1/videos","field":"client_task_id","type":"variable","value":"{task_id}","enabled":true,"query_by_task_id":true},{"domain":"127.0.0.1","field":"watermark","type":"boolean","value":"false","enabled":true}]}`)
	create := func() string {
		req := signedRequest(t, "POST", "/relay/"+schema.ID+"/v1/videos", []byte(`{"prompt":"sea","model":"alias","client_task_id":"untrusted"}`), map[string]string{HeaderUserID: "2", HeaderKeyID: "2", HeaderCredential: "test", HeaderModel: "actual", HeaderRequestedModel: "alias", HeaderUpstreamURL: up.URL, HeaderIdempotencyKey: "one"})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 202 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		var result struct {
			ID string `json:"task_id"`
		}
		json.Unmarshal(rec.Body.Bytes(), &result)
		return result.ID
	}
	id := create()
	awaitTask(t, store, id, func(task *Task) bool { return task.UpstreamTaskID == "provider123" })
	setRecoveryPoll(t, mgmt, `{"upstream_fields":[]}`)
	if create() != id {
		t.Fatal("rules changed original request fingerprint")
	}
	task := awaitTask(t, store, id, func(task *Task) bool { return task.Status == StatusSucceeded })
	if submitted.Load() != id || !task.QueryByTaskID || posts.Load() != 1 || gets.Load() != 2 || task.Usage == nil || task.UpstreamTaskID != "provider123" {
		t.Fatal(task.Status, posts.Load(), gets.Load())
	}
}

func TestRestartLookupNeverReposts(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		code             int
	}{
		{"found", `{"status":"completed","id":"platform"}`, StatusSucceeded, 200},
		{"bad query", `{"code":"invalid_client_task_id"}`, StatusRecoveryRequired, 400},
		{"failed", `{"submission_status":"submit_failed"}`, StatusFailed, 200},
		{"expired", `{}`, StatusRecoveryRequired, 410},
		{"mismatch", `{"status":"completed","id":"wrong","client_task_id":"another"}`, StatusRecoveryRequired, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.URL.Path != "/v1/videos/mtask_2" {
					t.Error("unsafe retry", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}))
			defer up.Close()
			root := t.TempDir()
			store, err := NewDiskStore(root)
			if err != nil {
				t.Fatal(err)
			}
			s := lookupTestSchema()
			s.Request.IdempotencyHeader = "Idempotency-Key"
			task := &Task{ID: "mtask_2", UserID: "2", KeyID: "2", Schema: s, SchemaID: s.ID, Status: StatusSubmitting, CreatedAt: time.Now(), QueryByTaskID: true, UpstreamURL: up.URL, Credential: "test", Request: &UpstreamRequest{Method: "POST", URL: up.URL, Body: []byte(`{"client_task_id":"mtask_2"}`)}}
			if err = store.Create(task); err != nil {
				t.Fatal(err)
			}
			reopened, err := NewDiskStore(root)
			if err != nil {
				t.Fatal(err)
			}
			tracker := NewTracker(reopened, nil, up.Client(), nil)
			defer tracker.Stop()
			tracker.ResumeAll()
			result := awaitTask(t, reopened, task.ID, func(task *Task) bool { return task.Status == tc.want })
			if calls.Load() != 1 || (tc.want == StatusRecoveryRequired && (result.autoQuery() || result.RequestData == nil)) || (tc.want == StatusSucceeded && result.UpstreamTaskID != "platform") {
				t.Fatal(result.Status, calls.Load())
			}
		})
	}
}

func TestLookupSubmissionAndQueryOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name             string
		createCode       int
		createBody, want string
		queries          int32
	}{
		{"disconnect", 0, "", StatusSucceeded, 3},
		{"submitting", 200, `{"submission_status":"submitting"}`, StatusSucceeded, 3},
		{"conflict", 409, `{"code":"client_task_id_conflict"}`, StatusRecoveryRequired, 1},
		{"invalid", 400, `{"code":"invalid_client_task_id"}`, StatusFailed, 0},
		{"expired", 410, `{"code":"client_task_id_expired"}`, StatusRecoveryRequired, 0},
		{"unknown", 200, `{"submission_status":"submit_unknown"}`, StatusSucceeded, 3},
		{"model unavailable", 503, `{"error":{"code":"model_not_found"}}`, StatusFailed, 0},
		{"unknown despite model error", 503, `{"submission_status":"submit_unknown","error":{"code":"model_not_found"}}`, StatusSucceeded, 3},
		{"overload", 503, `{"error":{"code":"system_cpu_overloaded"}}`, StatusFailed, 0},
		{"explicit failure", 503, `{"submission_status":"submit_failed"}`, StatusFailed, 0},
		{"unknown despite overload", 503, `{"submission_status":"submit_unknown","error":{"code":"system_cpu_overloaded"}}`, StatusSucceeded, 3},
		{"no receipt", 502, `{}`, StatusSucceeded, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts, gets atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					posts.Add(1)
					if tc.createCode == 0 {
						panic(http.ErrAbortHandler)
					}
					w.WriteHeader(tc.createCode)
					io.WriteString(w, tc.createBody)
					return
				}
				if r.Method != "GET" || r.URL.Path != "/v1/videos/mtask_2" {
					t.Error(r.Method, r.URL.Path)
				}
				n := gets.Add(1)
				if tc.queries == 3 {
					if n == 1 {
						w.WriteHeader(400)
						io.WriteString(w, `{"code":"task_not_exist","message":"task_not_exist"}`)
						return
					}
					if n == 2 {
						io.WriteString(w, `{"submission_status":"submitting"}`)
						return
					}
				}
				io.WriteString(w, `{"status":"completed","id":"platform"}`)
			}))
			defer up.Close()
			s := lookupTestSchema()
			s.Upstream.Query.PollIntervalSeconds = 0
			store := NewMemoryStore(nil)
			tracker := NewTracker(store, nil, up.Client(), nil)
			defer tracker.Stop()
			tracker.interval = time.Millisecond
			task := &Task{ID: "mtask_2", UserID: "2", KeyID: "2", Schema: s, SchemaID: s.ID, Status: StatusQueued, CreatedAt: time.Now(), QueryByTaskID: true, UpstreamURL: up.URL, Credential: "test", Request: &UpstreamRequest{Method: "POST", URL: up.URL + "/v1/videos", Header: http.Header{}, Body: []byte(`{"client_task_id":"mtask_2"}`)}}
			if err := store.Create(task); err != nil {
				t.Fatal(err)
			}
			tracker.Track(task)
			result := awaitTask(t, store, task.ID, func(task *Task) bool { return task.Status == tc.want })
			if posts.Load() != 1 || gets.Load() != tc.queries || (tc.want != StatusSucceeded && result.Usage != nil) || (tc.want == StatusRecoveryRequired && result.autoQuery()) {
				t.Error(posts.Load(), gets.Load(), result.Status)
			}
		})
	}
}
