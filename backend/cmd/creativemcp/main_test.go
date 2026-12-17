package main

import (
	"bytes"
	"encoding/base64"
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
	if !gjson.Get(w.Body.String(), `result.tools.#(name=="media_list_group_models").annotations.readOnlyHint`).Bool() {
		t.Fatal(w.Body.String())
	}
	w = rpc("tools/call", `{"name":"media_list_group_models","arguments":{"group":"精品"}}`, auth)
	if gjson.Get(w.Body.String(), "result.structuredContent.groups.0.models").Raw != `["paint-*","Fine"]` {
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

func TestCreativeUploadProgress(t *testing.T) {
	data := bytes.Repeat([]byte("test-image"), 110000)
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/auth") {
			w.WriteHeader(204)
			return
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(got, data) || !strings.HasSuffix(r.URL.Path, "/media_upload_image") || r.Header.Get("Authorization") != "Bearer grant-2" {
			t.Error("wrong binary upload")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"asset_id":"up-2","progress":100}`)
	}))
	defer main.Close()
	h := (bridge{main.URL, "test-secret", main.Client()}).handler("")
	for _, stream := range []bool{true, false} {
		meta := ""
		if stream {
			meta = `"_meta":{"progressToken":"upload2"},`
		}
		raw := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{` + meta + `"name":"media_upload_image","arguments":{"image_base64":"` + base64.StdEncoding.EncodeToString(data) + `"}}}`
		r := httptest.NewRequest("POST", "http://localhost/api/v1/mcp/media", strings.NewReader(raw))
		r.Header.Set("Authorization", "Bearer grant-2")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		out := w.Body.String()
		if w.Code != 200 || !strings.Contains(out, "up-2") || strings.Contains(out, "test-secret") {
			t.Fatal(w.Code, out[:min(len(out), 500)])
		}
		if !stream {
			if gjson.Get(out, "result.structuredContent.progress").Int() != 100 {
				t.Fatal(out)
			}
			continue
		}
		last, n := -1, 0
		for line := range strings.SplitSeq(out, "\n") {
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			msg := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if gjson.Get(msg, "method").String() != "notifications/progress" {
				continue
			}
			v := int(gjson.Get(msg, "params.progress").Int())
			if v <= last || n == 0 && v != 0 || gjson.Get(msg, "params.progressToken").String() != "upload2" {
				t.Fatal(msg)
			}
			last = v
			n++
		}
		if n < 4 || last != 100 {
			t.Fatal(out)
		}
	}
}

func TestCreativeDisabledUploadMessage(t *testing.T) {
	const message = "暂时无法上传你的图片或文件，请先自行上传，用浏览器确认 HTTPS 链接能打开后发给我。"
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/auth") {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(403)
		io.WriteString(w, `{"error":"`+message+`"}`)
	}))
	defer main.Close()
	handler := (bridge{main.URL, "test-secret", main.Client()}).handler("")
	for _, params := range []string{`{"name":"media_prepare_upload","arguments":{}}`, `{"name":"media_upload_image","arguments":{"image_base64":"eA=="}}`} {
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
