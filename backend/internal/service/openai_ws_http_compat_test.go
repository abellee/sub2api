package service

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newWSHTTPCompatFixture(t *testing.T, events ...[]byte) (*OpenAIGatewayService, *Account, *openAIWSCaptureConn) {
	t.Helper()
	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS = config.GatewayOpenAIWSConfig{
		Enabled: true, APIKeyEnabled: true, OAuthEnabled: true, ResponsesWebsocketsV2: true,
		MaxConnsPerAccount: 1, MaxIdlePerAccount: 1, ReadTimeoutSeconds: 3, WriteTimeoutSeconds: 3,
	}
	conn := &openAIWSCaptureConn{events: events}
	pool := newOpenAIWSConnPool(cfg)
	pool.setClientDialerForTest(&openAIWSCaptureDialer{conn: conn})
	t.Cleanup(pool.Close)
	svc := &OpenAIGatewayService{cfg: cfg, openaiWSPool: pool, toolCorrector: NewCodexToolCorrector(),
		cache: &stubGatewayCache{}, httpUpstream: &httpUpstreamRecorder{}}
	account := &Account{ID: 42, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1,
		Credentials: map[string]any{"api_key": "test-key"},
		Extra: map[string]any{"openai_ws_http_compat": true, "openai_responses_supported": true,
			"openai_apikey_responses_websockets_v2_enabled": true, "openai_apikey_responses_websockets_v2_mode": "ctx_pool"}}
	return svc, account, conn
}

func TestOpenAIWSHTTPCompatRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, path, field          string
		stream, oauth, passthrough bool
	}{
		{"json", "/v1/responses", "output.0.content.0.text", false, false, false},
		{"stream", "/v1/responses", "", true, true, false},
		{"passthrough", "/v1/responses", "output.0.content.0.text", false, false, true},
		{"chat", "/v1/chat/completions", "choices.0.message.content", false, false, false},
		{"messages", "/v1/messages", "content.0.text", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, account, conn := newWSHTTPCompatFixture(t,
				[]byte(`{"type":"response.created","response":{"id":"resp_compat","model":"gpt-5.4","status":"in_progress"}}`),
				[]byte(`{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"hello"}`),
				[]byte(`{"type":"response.completed","response":{"id":"resp_compat","model":"gpt-5.4","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":12,"output_tokens":3}}}`))
			if tc.oauth {
				account.Type = AccountTypeOAuth
				account.Credentials = map[string]any{"access_token": "test-token"}
				account.Extra["openai_oauth_responses_websockets_v2_enabled"] = true
			}
			if tc.passthrough {
				svc.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
				account.Extra["openai_passthrough"] = true
				account.Extra["openai_apikey_responses_websockets_v2_mode"] = "passthrough"
			}
			body := []byte(fmt.Sprintf(`{"model":"gpt-5.4","input":[{"role":"user","content":"hi"}],"stream":%t}`, tc.stream))
			if tc.path != "/v1/responses" {
				body = []byte(`{"model":"gpt-5.4","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("api_key", &APIKey{ID: 2})
			var result *OpenAIForwardResult
			var err error
			switch tc.path {
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
			case "/v1/messages":
				result, err = svc.ForwardAsAnthropic(context.Background(), c, account, body, "", "")
			default:
				SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
				result, err = svc.Forward(context.Background(), c, account, body)
			}
			require.NoError(t, err, rec.Body.String())
			require.NotNil(t, result)
			require.True(t, result.OpenAIWSMode)
			require.Equal(t, tc.stream, result.Stream)
			require.EqualValues(t, 12, result.Usage.InputTokens)
			require.EqualValues(t, 3, result.Usage.OutputTokens)
			require.Nil(t, svc.httpUpstream.(*httpUpstreamRecorder).lastReq)
			require.Equal(t, "response.create", conn.lastWrite["type"])
			require.Equal(t, true, conn.lastWrite["stream"])
			require.Equal(t, http.StatusOK, rec.Code)
			if tc.stream {
				require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
				require.Contains(t, rec.Body.String(), "response.output_text.delta")
				require.Contains(t, rec.Body.String(), "response.completed")
			} else {
				require.True(t, gjson.ValidBytes(rec.Body.Bytes()))
				require.Equal(t, "hello", gjson.Get(rec.Body.String(), tc.field).String(), rec.Body.String())
			}
		})
	}
}

func TestOpenAIWSHTTPCompatGates(t *testing.T) {
	for _, reason := range []string{"unchecked", "mode_off", "bridge", "global_off", "force_http", "account_force_http", "v1_only", "background", "compact", "input_tokens"} {
		t.Run(reason, func(t *testing.T) {
			svc, account, _ := newWSHTTPCompatFixture(t)
			path, body := "/v1/responses", `{}`
			switch reason {
			case "unchecked":
				delete(account.Extra, "openai_ws_http_compat")
			case "mode_off":
				account.Extra["openai_apikey_responses_websockets_v2_mode"] = "off"
			case "bridge":
				account.Extra["openai_apikey_responses_websockets_v2_mode"] = "http_bridge"
			case "global_off":
				svc.cfg.Gateway.OpenAIWS.Enabled = false
			case "force_http":
				svc.cfg.Gateway.OpenAIWS.ForceHTTP = true
			case "account_force_http":
				account.Extra["openai_ws_force_http"] = true
			case "v1_only":
				svc.cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = false
				svc.cfg.Gateway.OpenAIWS.ResponsesWebsockets = true
			case "background":
				body = `{"background":true}`
			default:
				path += "/" + reason
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, path, nil)
			decision := svc.resolveOpenAIResponsesTransport(context.Background(), c, account, []byte(body), OpenAIClientTransportHTTP)
			require.Equal(t, OpenAIUpstreamTransportHTTPSSE, decision.Transport)
			require.False(t, decision.httpCompat)
		})
	}
}

func TestOpenAIWSHTTPCompatRejectedCreate(t *testing.T) {
	svc, account, conn := newWSHTTPCompatFixture(t, []byte(`{"type":"error","error":{"type":"invalid_request_error","message":"invalid input"}}`))
	body := []byte(`{"model":"gpt-5.4","input":"hi"}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	_, err := svc.Forward(context.Background(), c, account, body)
	require.Error(t, err)
	require.Nil(t, svc.httpUpstream.(*httpUpstreamRecorder).lastReq)
	require.Len(t, conn.writes, 1)
	require.True(t, conn.closed)
}
