package handler

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/audit-sdk/auditclient"
	"github.com/Wei-Shaw/sub2api/audit-sdk/auditcore"
	"github.com/Wei-Shaw/sub2api/audit-sdk/auditrpc"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func TestModelSessionCaptureLeavesBusinessStatusHeadersAndBodyUnchanged(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	t.Setenv("AUDIT_SDK_STORAGE", "postgres")
	t.Setenv("AUDIT_SDK_POSTGRES_DSN", dsn)
	for _, scenario := range []struct {
		name        string
		status      int
		streamError bool
		panicValue  bool
		canceled    bool
	}{{"success", 200, false, false, false}, {"business failure", 429, false, false, false}, {"stream failure", 200, true, false, false}, {"panic", 200, false, true, false}, {"canceled", 200, false, false, true}} {
		t.Run(scenario.name, func(t *testing.T) {
			offline := httptest.NewServer(auditrpc.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }), false))
			defer offline.Close()
			dir := t.TempDir()
			client, err := auditclient.New(auditclient.Config{RelayURL: offline.URL, Token: strings.Repeat("t", 32), SpoolDir: dir, SpoolBytes: 1 << 20})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			client.SetPolicy(auditcore.Policy{Version: 1, Enabled: true, Models: []string{"test-model"}})
			router := gin.New()
			router.Use(gin.CustomRecovery(func(c *gin.Context, v any) { c.Abort() }))
			router.Use(ModelSessionCaptureCompletion())
			// Exercise the real production nesting: ops releases its pooled
			// writer before outer audit completion, while modelSessionWriter
			// remains installed in c.Writer.
			router.Use(OpsErrorLoggerMiddleware(nil))
			requestContext, cancel := context.WithCancel(context.Background())
			defer cancel()
			router.POST("/v1/responses", func(c *gin.Context) {
				input := []byte("input")
				ctx, s := client.CaptureRequest(c.Request.Context(), auditcore.Meta{UserID: 1, Model: "test-model"}, c.Request.Header, input)
				clear(input)
				c.Request = c.Request.WithContext(ctx)
				c.Writer = &modelSessionWriter{ResponseWriter: c.Writer, session: s}
				c.Header("X-Business", "unchanged")
				c.Status(scenario.status)
				chunk := []byte("data: ")
				_, _ = c.Writer.Write(chunk)
				clear(chunk)
				_, _ = c.Writer.WriteString("hello\n\n")
				c.Writer.Flush()
				if scenario.streamError {
					service.MarkOpsStreamError(c, "error", "test", 500)
				}
				if scenario.canceled {
					cancel()
				}
				if scenario.panicValue {
					panic("business panic")
				}
			})
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader("input")).WithContext(requestContext))
			if w.Code != scenario.status || w.Body.String() != "data: hello\n\n" || w.Header().Get("X-Business") != "unchanged" {
				t.Fatalf("business output changed: %d %q", w.Code, w.Body.String())
			}
			w.Header().Set("X-Business", "reused-after-handler")
			// Backup admission is asynchronous; a clean shutdown commits its
			// queue before another instance reopens the durable events.
			client.Close()
			queue, err := auditcore.OpenSDKStorage(context.Background(), filepath.Join(dir, "pending"), 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := queue.Close(); err != nil {
					t.Error(err)
				}
			})
			items, err := queue.Items(4096)
			if err != nil {
				t.Fatal(err)
			}
			var end auditcore.Event
			var response auditcore.Event
			var body []byte
			var input []byte
			var requestFinal, responseFinal int
			for i, item := range items {
				b, err := queue.Read(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				frame, err := auditcore.DecodeCaptureFrame(b)
				if err != nil {
					t.Fatal(err)
				}
				if frame.Sequence != int64(i+1) {
					t.Fatalf("out of order frame %d", frame.Sequence)
				}
				e := frame.Event
				if e.Direction == "client-request" {
					input = append(input, e.Body...)
					if e.Final {
						requestFinal++
					}
				}
				if e.Direction == "client-response" {
					body = append(body, e.Body...)
					if e.Final {
						responseFinal++
						if len(e.Body) != 0 || e.Status != scenario.status || e.Failed != (scenario.streamError || scenario.panicValue || scenario.canceled) {
							t.Fatalf("bad client response final marker %+v", e)
						}
					}
				}
				if e.Kind == "end" {
					end = e
				}
				if e.Direction == "client-response" && e.Headers != nil {
					response = e
				}
			}
			if end.Kind != "end" || end.Status != scenario.status || end.Failed != (scenario.streamError || scenario.panicValue || scenario.canceled) {
				t.Fatalf("bad completion event %+v", end)
			}
			if response.Status != scenario.status || response.Headers.Get("X-Business") != "unchanged" {
				t.Fatalf("lost final response metadata %+v", response)
			}
			if requestFinal != 1 || responseFinal != 1 {
				t.Fatalf("client directions not sealed once: request=%d response=%d", requestFinal, responseFinal)
			}
			if !bytes.Equal(body, []byte("data: hello\n\n")) || string(input) != "input" || !w.Flushed {
				t.Fatal("buffer reuse, stream bytes or Flush changed")
			}
		})
	}
}

func TestModelSessionCaptureDoesNotCaptureUnrelatedRoutes(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/settings", nil)
	before := c.Request.Context()
	beginModelSessionCapture(c, &service.APIKey{ID: 1, UserID: 1}, "test", nil, "http")
	if c.Request.Context() != before || auditclient.FromContext(c.Request.Context()) != nil {
		t.Fatal("unrelated route captured")
	}
	_ = context.Background()
}

func TestModelSessionCaptureUsesSDKSessionIdentity(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	// Default is process-wide; isolate it from other handler tests.
	if os.Getenv("SUB2API_AUDIT_IDENTITY_TEST") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestModelSessionCaptureUsesSDKSessionIdentity$", "-test.v")
		cmd.Env = append(os.Environ(), "SUB2API_AUDIT_IDENTITY_TEST=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("adapter test failed: %v\n%s", err, out)
		}
		return
	}
	t.Setenv("AUDIT_SDK_STORAGE", "postgres")
	t.Setenv("AUDIT_SDK_POSTGRES_DSN", dsn)
	relay := httptest.NewServer(auditrpc.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }), false))
	defer relay.Close()
	dir := t.TempDir()
	t.Setenv("AUDIT_CLIENT_CONFIG", "")
	t.Setenv("AUDIT_RELAY_URL", relay.URL)
	t.Setenv("AUDIT_SERVICE_TOKEN", strings.Repeat("t", 32))
	t.Setenv("AUDIT_SPOOL_DIR", dir)
	client := auditclient.Default()
	if client == nil {
		t.Fatal("audit client not initialized")
	}
	defer client.Close()
	client.SetPolicy(auditcore.Policy{Version: 1, Enabled: true, Models: []string{"test-model"}})
	cases := []struct {
		name, body, header, session, source string
	}{
		{"header", `{}`, "conversation", "conversation", "header:x-conversation-id"},
		{"body", `{"client_metadata":{"conversation_id":"conversation"}}`, "", "conversation", "body:client_metadata.conversation_id"},
		{"cache key", `{"prompt_cache_key":"shared-cache"}`, "", "", "generated:missing"},
		{"conflicting identities", `{"session_id":"different"}`, "conversation", "", "generated:conflict"},
		{"missing identity", `{}`, "", "", "generated:missing"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(ModelSessionCaptureCompletion())
			router.POST("/v1/responses", func(c *gin.Context) {
				beginModelSessionCapture(c, &service.APIKey{ID: int64(i + 1), UserID: 2}, "test-model", []byte(tc.body), "http")
				if auditclient.FromContext(c.Request.Context()) == nil {
					t.Error("request was not captured")
				}
				c.String(http.StatusOK, "unchanged")
			})
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(tc.body))
			if tc.header != "" {
				req.Header.Set("X-Conversation-Id", tc.header)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusOK || w.Body.String() != "unchanged" {
				t.Fatal("business response changed")
			}
		})
	}
	client.Close()
	queue, err := auditcore.OpenSDKStorage(context.Background(), filepath.Join(dir, "pending"), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	items, err := queue.Items(4096)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[int64]bool)
	for _, item := range items {
		b, err := queue.Read(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		frame, err := auditcore.DecodeCaptureFrame(b)
		if err != nil {
			t.Fatal(err)
		}
		if frame.Event.Kind != "begin" || frame.Event.Meta == nil {
			continue
		}
		meta := frame.Event.Meta
		if meta.APIKeyID < 1 || meta.APIKeyID > int64(len(cases)) || seen[meta.APIKeyID] {
			t.Fatalf("unexpected begin metadata: %+v", meta)
		}
		seen[meta.APIKeyID] = true
		want := cases[meta.APIKeyID-1].session
		if want != "" {
			want = "session-" + auditcore.Digest([]byte(want))
			want = "session-" + auditcore.Digest([]byte(fmt.Sprintf("session-v1:2:%d\x00%s", meta.APIKeyID, want)))
			if meta.Session != want {
				t.Errorf("%s: session = %q, want %q", cases[meta.APIKeyID-1].name, meta.Session, want)
			}
		} else if !strings.HasPrefix(meta.Session, "session-") || len(meta.Session) <= len("session-") {
			t.Errorf("%s: missing generated session", cases[meta.APIKeyID-1].name)
		}
		if meta.SessionSource != cases[meta.APIKeyID-1].source {
			t.Errorf("%s: session source = %q", cases[meta.APIKeyID-1].name, meta.SessionSource)
		}
	}
	if len(seen) != len(cases) {
		t.Fatalf("captured %d of %d requests", len(seen), len(cases))
	}
}
