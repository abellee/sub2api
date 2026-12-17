package main

import (
	"github.com/tidwall/gjson"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreativeStreamableHTTP(t *testing.T) {
	var calls atomic.Int32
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
		if r.URL.Path != "/api/v1/internal/creative/media_generate_image" || gjson.GetBytes(body, "prompt").String() != "tree" || gjson.GetBytes(body, "group").String() != "精品" {
			t.Errorf("unexpected call %s %s", r.URL.Path, body)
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
	if n := gjson.Get(w.Body.String(), "result.tools.#").Int(); n != 7 {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_generate_image","arguments":{"operation_id":"sample-002","prompt":"tree","group_id":4}}`, auth)
	if calls.Load() != 0 || !gjson.Get(w.Body.String(), "error").Exists() && !gjson.Get(w.Body.String(), "result.isError").Bool() {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_generate_image","arguments":{"operation_id":"sample-002","prompt":"tree","group":"精品"}}`, auth)
	body := w.Body.String()
	if calls.Load() != 1 || gjson.Get(body, "result.structuredContent.task_id").String() != "mtask_2" || strings.Contains(body, auth) || strings.Contains(body, "test-secret") {
		t.Fatal(body)
	}
}
