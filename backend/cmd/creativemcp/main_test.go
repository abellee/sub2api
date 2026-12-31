package main

import (
	"context"
	"github.com/tidwall/gjson"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreativeStreamableHTTP(t *testing.T) {
	var calls, reports atomic.Int32
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Creative-Service") != "test-secret" {
			t.Error("missing service identity")
		}
		if r.Header.Get("Authorization") != "Bearer grant-2" {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://example.test/.well-known/oauth-protected-resource/api/v1/mcp/media"`)
			w.WriteHeader(401)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/auth") {
			w.WriteHeader(204)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/report_error") {
			i := reports.Add(1)
			if i > 2 || gjson.GetBytes(body, "code").String() != "invalid_arguments" || gjson.GetBytes(body, "field").String() != []string{"response_format", "group_id"}[i-1] || strings.Contains(string(body), "tree") || strings.Contains(string(body), "b64_json") || strings.Contains(string(body), "prompt") {
				t.Errorf("unexpected MCP report %s", body)
			}
			w.WriteHeader(204)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/media_list_group_models") {
			if gjson.GetBytes(body, "group").String() != "精品" {
				t.Errorf("unexpected group query %s", body)
			}
			io.WriteString(w, `{"groups":[{"group":"Studio","allowlist_enabled":true,"models":["paint-*","Fine"]}]}`)
			return
		}
		if r.URL.Path != "/api/v1/internal/creative/media_generate_image" || gjson.GetBytes(body, "prompt").String() != "tree" || gjson.GetBytes(body, "group").String() != "精品" {
			t.Errorf("unexpected call %s %s", r.URL.Path, body)
		}
		if gjson.GetBytes(body, "size").String() != "8K" || gjson.GetBytes(body, "model").String() != "gemini-nano-banana-3" {
			t.Errorf("lost 8K request: %s", body)
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"task_id":"mtask_2","status":"processing"}`)
	}))
	defer main.Close()
	handler := (bridge{main.URL, "test-secret", main.Client()}).handler("")
	rpc := func(method, params, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		r.Header.Set("Authorization", auth)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := rpc("tools/list", "{}", "")
	if w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), "mcp/media") {
		t.Fatal(w)
	}
	const auth = "Bearer grant-2"
	w = rpc("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`, auth)
	if w.Code != 200 || !gjson.Get(w.Body.String(), "result.serverInfo").Exists() {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/list", "{}", auth)
	if n := gjson.Get(w.Body.String(), "result.tools.#").Int(); n != 9 {
		t.Fatal(w.Body.String())
	}
	for _, removed := range []string{"response_format", "output_index", "offset"} {
		if gjson.Get(w.Body.String(), `result.tools.#(name=="media_get_task").inputSchema.properties.`+removed).Exists() {
			t.Fatal(removed)
		}
	}
	for _, field := range []string{"first_frame", "last_frame", "reference_videos", "reference_audios", "wait_seconds"} {
		if !gjson.Get(w.Body.String(), `result.tools.#(name=="media_generate_video").inputSchema.properties.`+field).Exists() {
			t.Fatal(field)
		}
	}
	if !gjson.Get(w.Body.String(), `result.tools.#(name=="media_list_group_models").annotations.readOnlyHint`).Bool() {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_list_group_models","arguments":{"group":"精品"}}`, auth)
	if gjson.Get(w.Body.String(), "result.structuredContent.groups.0.models").Raw != `["paint-*","Fine"]` {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_get_task","arguments":{"task_id":"mtask_2","response_format":"b64_json"}}`, auth)
	if calls.Load() != 0 || !gjson.Get(w.Body.String(), "error").Exists() && !gjson.Get(w.Body.String(), "result.isError").Bool() {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_generate_image","arguments":{"operation_id":"sample-002","prompt":"tree","group_id":4}}`, auth)
	if calls.Load() != 0 || !gjson.Get(w.Body.String(), "error").Exists() && !gjson.Get(w.Body.String(), "result.isError").Bool() {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_generate_image","arguments":{"operation_id":"sample-002","prompt":"tree","group":"精品","model":"gemini-nano-banana-3","size":"8K"}}`, auth)
	body := w.Body.String()
	if reports.Load() != 2 {
		t.Errorf("got %d validation reports", reports.Load())
	}
	if calls.Load() != 1 || gjson.Get(body, "result.structuredContent.task_id").String() != "mtask_2" || strings.Contains(body, auth) || strings.Contains(body, "test-secret") {
		t.Fatal(body)
	}
}

func TestCreativeDirectUploadSecrets(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/auth") {
			w.WriteHeader(204)
			return
		}
		data, _ := io.ReadAll(r.Body)
		if gjson.GetBytes(data, "challenge").String() != strings.Repeat("a", 64) {
			t.Error("missing challenge")
		}
		io.WriteString(w, `{"approved":true,"upload_token":"secret-1","urls":["secret-2"]}`)
	}))
	defer host.Close()
	h := (bridge{host.URL, "test-secret", host.Client()}).handler("")
	r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"media_prepare_upload","arguments":{"challenge":"`+strings.Repeat("a", 64)+`"}}}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !gjson.Get(w.Body.String(), "result.structuredContent.approved").Bool() || strings.Contains(w.Body.String(), "secret-") {
		t.Fatal(w.Body.String())
	}
}
func TestCreativeBatchUpload(t *testing.T) {
	args := `{"challenges":["` + strings.Repeat("a", 64) + `","` + strings.Repeat("b", 64) + `"]}`
	var approvals atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/auth") {
			w.WriteHeader(204)
			return
		}
		data, _ := io.ReadAll(r.Body)
		if string(data) == "{}" {
			io.WriteString(w, `{"client_url":"https://example.test/client.py","max_files":2,"upload_token":"private-value"}`)
			return
		}
		if string(data) != args {
			t.Errorf("unexpected batch: %s", data)
		}
		approvals.Add(1)
		io.WriteString(w, `{"approved":true,"urls":["private-value"]}`)
	}))
	defer host.Close()
	h := (bridge{host.URL, "test-secret", host.Client()}).handler("")
	for _, input := range []string{"{}", args} {
		r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"media_prepare_upload","arguments":`+input+`}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		content := gjson.Get(body, "result.structuredContent")
		if strings.Contains(body, "private-value") || (input == "{}" && content.Get("max_files").Int() != 2) || (input == args && !content.Get("approved").Bool()) {
			t.Fatal(body)
		}
	}
	if approvals.Load() != 1 {
		t.Fatal("expected one approval for the batch")
	}
}

func TestCreativeUploadArgumentErrors(t *testing.T) {
	var reports []string
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/auth"):
		case strings.HasSuffix(r.URL.Path, "/report_error"):
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "private") {
				t.Error("invalid input was forwarded")
			}
			reports = append(reports, gjson.GetBytes(body, "field").String())
		default:
			t.Error("invalid arguments reached upload approval")
		}
		w.WriteHeader(204)
	}))
	defer host.Close()
	h := (bridge{host.URL, "test-secret", host.Client()}).handler("")
	for _, args := range []string{`{"challenge":"challenge=private"}`, `{"challenges":["private"]}`} {
		r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"media_prepare_upload","arguments":`+args+`}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		if !gjson.Get(body, "result.isError").Bool() || !strings.Contains(body, "64") || strings.Contains(body, "private") {
			t.Fatal("expected safe upload guidance", body)
		}
	}
	if strings.Join(reports, ",") != "challenge,challenges" {
		t.Fatal(reports)
	}
}

func TestCreativeDisabledUploadMessage(t *testing.T) {
	const message = "暂时无法上传你的图片或文件，请先自行上传，用浏览器确认 HTTPS 链接能打开后发给我。"
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/auth") {
			w.WriteHeader(204)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/report_error") {
			t.Error("duplicate report")
		}
		w.Header().Set("X-Creative-Host", "1")
		w.WriteHeader(403)
		io.WriteString(w, `{"error":"`+message+`"}`)
	}))
	defer main.Close()
	handler := (bridge{main.URL, "test-secret", main.Client()}).handler("")
	for _, params := range []string{`{"name":"media_prepare_upload","arguments":{}}`} {
		r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+params+`}`))
		r.Header.Set("Authorization", "Bearer grant-2")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		result := gjson.Get(w.Body.String(), "result")
		if !result.Get("isError").Bool() || result.Get("content.0.text").String() != message {
			t.Fatal(w.Body.String())
		}
	}
}

func TestCreativeVideoProgress(t *testing.T) {
	var jobs, polls atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer grant-2" {
			t.Error("grant missing")
		}
		if gjson.GetBytes(data, "wait_seconds").Exists() {
			t.Error("transport option passed to host")
		}
		switch r.URL.Path {
		case "/api/v1/internal/creative/auth":
			w.WriteHeader(204)
		case "/api/v1/internal/creative/media_generate_video":
			jobs.Add(1)
			if gjson.GetBytes(data, "first_frame").String() != "B" || gjson.GetBytes(data, "last_frame").String() != "A" || gjson.GetBytes(data, "references").Exists() {
				t.Errorf("lost roles: %s", data)
			}
			io.WriteString(w, `{"operation_id":"sample-02","status":"processing","poll_after_seconds":1}`)
		case "/api/v1/internal/creative/media_get_task":
			polls.Add(1)
			if string(data) != `{"operation_id":"sample-02"}` {
				t.Errorf("bad poll %s", data)
			}
			io.WriteString(w, `{"operation_id":"sample-02","status":"completed"}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer host.Close()
	h := (bridge{host.URL, "test-secret", host.Client()}).handler("")
	r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"_meta":{"progressToken":"progress-2"},"name":"media_generate_video","arguments":{"operation_id":"sample-02","model":"seedance-2.5","prompt":"第二张开场，第一张结尾","first_frame":"B","last_frame":"A","wait_seconds":5}}}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer grant-2")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || jobs.Load() != 1 || polls.Load() != 1 || !strings.Contains(body, "notifications/progress") || !strings.Contains(body, "completed") {
		t.Fatal(w.Code, body)
	}
}

func TestCreativeTransportReport(t *testing.T) {
	var reports atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Creative-Host", "1")
		if strings.HasSuffix(r.URL.Path, "/report_error") {
			reports.Add(1)
			data, _ := io.ReadAll(r.Body)
			if string(data) != `{"code":"invalid_response","tool":"media_generate_image","operation_id":"operation-02"}` {
				t.Errorf("bad report: %s", data)
			}
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, "broken")
	}))
	defer host.Close()
	b := bridge{host.URL, "test-secret", host.Client()}
	_, result := b.invoke(context.Background(), "Bearer grant-2", "media_generate_image", object{"operation_id": "operation-02", "model": "sk-secret", "prompt": "private", "references": []string{"https://example.test/?sig=hidden"}})
	if result == nil || !result.IsError {
		t.Fatal(result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b.invoke(ctx, "Bearer grant-2", "media_get_task", nil)
	if reports.Load() != 1 {
		t.Fatal(reports.Load())
	}
}
