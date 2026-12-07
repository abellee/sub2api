package repository

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/audit-sdk/auditclient"
	"github.com/Wei-Shaw/sub2api/audit-sdk/auditcore"
	"github.com/Wei-Shaw/sub2api/audit-sdk/auditrpc"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lifecycleUsageLogRepo struct {
	service.UsageLogRepository
	logs []*service.UsageLog
}

func (r *lifecycleUsageLogRepo) Create(ctx context.Context, log *service.UsageLog) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.logs = append(r.logs, log)
	return true, nil
}

type lifecycleBillingRepo struct {
	service.UsageBillingRepository
	commands []*service.UsageBillingCommand
}

func (r *lifecycleBillingRepo) Apply(ctx context.Context, cmd *service.UsageBillingCommand) (*service.UsageBillingApplyResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.commands = append(r.commands, cmd)
	return &service.UsageBillingApplyResult{Applied: true}, nil
}

type lifecycleDisconnectedWriter struct {
	gin.ResponseWriter
	disconnect context.CancelFunc
}

func (w *lifecycleDisconnectedWriter) Write([]byte) (int, error) {
	w.disconnect()
	return 0, errors.New("client disconnected")
}

func (w *lifecycleDisconnectedWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

// Exercise the real forwarding and RecordUsage services with the real HTTP
// upstream. Only the persistence boundary is replaced: closing an attempt must
// not cancel the detached stream before its final usage reaches billing.
func TestHTTPUpstreamForwardDrainsUsageAfterClientDisconnect(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	t.Setenv("AUDIT_SDK_STORAGE", "postgres")
	t.Setenv("AUDIT_SDK_POSTGRES_DSN", dsn)
	gin.SetMode(gin.TestMode)
	clientCtx, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	offline := httptest.NewServer(auditrpc.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }), false))
	defer offline.Close()
	audit, err := auditclient.New(auditclient.Config{RelayURL: offline.URL, Token: strings.Repeat("t", 32), SpoolDir: t.TempDir(), SpoolBytes: 8 << 20})
	require.NoError(t, err)
	defer audit.Close()
	audit.SetPolicy(auditcore.Policy{Version: 1, Enabled: true, Models: []string{"gpt-5.1"}})
	clientCtx, capture := audit.CaptureRequest(clientCtx, auditcore.Meta{UserID: 1, Model: "gpt-5.1", Stream: true}, nil, nil)
	require.NotNil(t, capture)
	releaseUsage := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseUsage) }) }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "lifecycle-billing")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
		_ = http.NewResponseController(w).Flush()
		select {
		case <-releaseUsage:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_lifecycle\",\"status\":\"completed\",\"usage\":{\"input_tokens\":17,\"output_tokens\":8,\"total_tokens\":25}}}\n\n")
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	defer release()

	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	cfg.Security.URLAllowlist.AllowPrivateHosts = true
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	cfg.Gateway.StreamKeepaliveInterval = 1
	upstream := NewHTTPUpstream(cfg)
	usageRepo := &lifecycleUsageLogRepo{}
	billingRepo := &lifecycleBillingRepo{}
	svc := service.NewOpenAIGatewayService(
		nil, usageRepo, billingRepo, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, nil, upstream,
		&service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil,
	)
	account := &service.Account{
		ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Concurrency: 1,
		Credentials: map[string]any{"base_url": srv.URL, "api_key": "test-key"},
	}
	body := []byte(`{"model":"gpt-5.1","stream":true,"input":"hello"}`)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(string(body))).WithContext(clientCtx)
	c.Writer = &lifecycleDisconnectedWriter{ResponseWriter: c.Writer, disconnect: disconnect}

	type forwardResult struct {
		result *service.OpenAIForwardResult
		err    error
	}
	done := make(chan forwardResult, 1)
	go func() {
		result, err := svc.Forward(clientCtx, c, account, body)
		done <- forwardResult{result, err}
	}()
	select {
	case <-clientCtx.Done():
	case got := <-done:
		t.Fatalf("forward returned before downstream disconnect: %v", got.err)
	case <-time.After(5 * time.Second):
		t.Fatal("downstream did not receive the first event")
	}
	release()
	select {
	case got := <-done:
		require.NoError(t, got.err)
		require.NotNil(t, got.result)
		require.Equal(t, 17, got.result.Usage.InputTokens)
		require.Equal(t, 8, got.result.Usage.OutputTokens)
		// RecordUsage must still work with the cancelled downstream context.
		require.NoError(t, svc.RecordUsage(clientCtx, &service.OpenAIRecordUsageInput{
			Result: got.result, APIKey: &service.APIKey{ID: 2},
			User: &service.User{ID: 3}, Account: account,
		}))
	case <-time.After(5 * time.Second):
		t.Fatal("forward did not finish draining usage")
	}
	require.Len(t, billingRepo.commands, 1)
	capture.Complete(nil, 200, true)
	require.Len(t, usageRepo.logs, 1)
	require.Equal(t, 17, usageRepo.logs[0].InputTokens)
	require.Equal(t, 8, usageRepo.logs[0].OutputTokens)
	require.Greater(t, usageRepo.logs[0].ActualCost, 0.0)
	s, ok := upstream.(*httpUpstreamService)
	require.True(t, ok)
	requireNoUpstreamInFlight(t, s)
	for _, entry := range s.clients {
		entry.client.CloseIdleConnections()
	}
}

func TestHTTPUpstreamAnthropicDisconnectBillsFinalUsagePastDrainInterval(t *testing.T) {
	gin.SetMode(gin.TestMode)
	clientCtx, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "anthropic-disconnect-billing")
		_, _ = io.WriteString(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":15,\"cache_creation_input_tokens\":29889}}}\n\n")
		_ = http.NewResponseController(w).Flush()
		for range 15 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
				_, _ = io.WriteString(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
				_ = http.NewResponseController(w).Flush()
			}
		}
		_, _ = io.WriteString(w, "data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":47767}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 0.42
	cfg.Security.URLAllowlist.AllowPrivateHosts = true
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	cfg.Gateway.StreamDataIntervalTimeout = 1
	upstream := NewHTTPUpstream(cfg)
	usageRepo := &lifecycleUsageLogRepo{}
	billingRepo := &lifecycleBillingRepo{}
	svc := service.NewGatewayService(
		nil, nil, usageRepo, billingRepo, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, nil, nil, upstream,
		&service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	account := &service.Account{
		ID: 1, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey,
		Concurrency: 1,
		Credentials: map[string]any{"base_url": srv.URL, "api_key": "test-key"},
		Extra:       map[string]any{"anthropic_passthrough": true},
	}
	body := []byte(`{"model":"claude-sonnet-5-5","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
	parsed, err := service.ParseGatewayRequest(service.NewRequestBodyRef(body), service.PlatformAnthropic)
	require.NoError(t, err)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(string(body))).WithContext(clientCtx)
	c.Writer = &lifecycleDisconnectedWriter{ResponseWriter: c.Writer, disconnect: disconnect}
	result, err := svc.Forward(clientCtx, c, account, parsed)
	require.NoError(t, err)
	require.ErrorIs(t, clientCtx.Err(), context.Canceled)
	require.NotNil(t, result)
	require.True(t, result.ClientDisconnect)
	require.Equal(t, 47767, result.Usage.OutputTokens)
	require.Equal(t, 29889, result.Usage.CacheCreationInputTokens)
	require.NoError(t, svc.RecordUsage(clientCtx, &service.RecordUsageInput{
		Result: result, APIKey: &service.APIKey{ID: 2},
		User: &service.User{ID: 3}, Account: account,
	}))
	require.Len(t, billingRepo.commands, 1)
	require.Len(t, usageRepo.logs, 1)
	require.Equal(t, 47767, usageRepo.logs[0].OutputTokens)
	require.Greater(t, usageRepo.logs[0].OutputCost, 0.0)
	s, ok := upstream.(*httpUpstreamService)
	require.True(t, ok)
	requireNoUpstreamInFlight(t, s)
	for _, entry := range s.clients {
		entry.client.CloseIdleConnections()
	}
}
