package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestOAuthRequestLatencyHTTP(t *testing.T) {
	g := &OpenAIGatewayService{}
	ops := &OpsService{openAIGatewayService: g}
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "client-id")
	req := httptest.NewRequestWithContext(ctx, "GET", "https://example.test/", nil)
	for _, mode := range []string{"direct", "proxy", "fixed"} {
		t.Run(mode, func(t *testing.T) {
			a.Extra = nil
			proxy := ""
			if mode == "fixed" {
				a.Extra = map[string]any{OpenAIFixedIPv6Key: "2001:db8::5"}
			}
			if mode == "proxy" {
				proxy = "http://proxy.test"
			}
			send := func(r *http.Request, _ string, _ *Account) (*http.Response, error) {
				row := ops.OAuthRequestLatencies(2)[0]
				require.True(t, row.Active)
				require.Nil(t, row.FirstResponseMS)
				require.Equal(t, "client-id", row.RequestID)
				require.Equal(t, "HTTP", row.Transport)
				trace := httptrace.ContextClientTrace(r.Context())
				trace.GotFirstResponseByte()
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("response"))}, nil
			}
			resp, err := g.observeOAuthHTTP(req, proxy, a, send)
			require.NoError(t, err)
			active := ops.OAuthRequestLatencies(2)[0]
			require.True(t, active.Active)
			require.NotNil(t, active.FirstResponseMS)
			_, err = io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			latest := ops.OAuthRequestLatencies(2)[0]
			require.Equal(t, active.Sequence, latest.Sequence)
			require.False(t, latest.Active)
			require.GreaterOrEqual(t, latest.ElapsedMS, *latest.FirstResponseMS)
			require.True(t, active.Active)
			require.Empty(t, ops.OAuthRequestLatencies(3))
		})
	}
	require.Len(t, ops.OAuthRequestLatencies(2), 3)
	_, err := g.observeOAuthHTTP(req, "", a, func(*http.Request, string, *Account) (*http.Response, error) { return nil, context.Canceled })
	require.ErrorIs(t, err, context.Canceled)
	last := ops.OAuthRequestLatencies(2)[0]
	require.False(t, last.Active)
	require.Nil(t, last.FirstResponseMS)
}

func TestOAuthRequestLatencyWSTurns(t *testing.T) {
	g := &OpenAIGatewayService{}
	ops := &OpsService{openAIGatewayService: g}
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	ctx := context.Background()
	_, _, _ = g.oauthConnections.start(ctx, a.ID, true)
	require.Empty(t, ops.OAuthRequestLatencies(2), "an idle dial is not a request")
	long := g.startOAuthWSTurn(ctx, a)
	long.StartedAt = long.StartedAt.Add(-3 * time.Second)
	long.firstResponse()
	ms := *long.FirstResponseMS
	require.GreaterOrEqual(t, ms, int64(3000))
	long.StartedAt = long.StartedAt.Add(-time.Second)
	long.firstResponse()
	for i := 0; i < 8; i++ {
		turn := g.startOAuthWSTurn(ctx, a)
		turn.firstResponse()
		turn.finish()
	}
	rows := ops.OAuthRequestLatencies(2)
	require.Len(t, rows, 6)
	require.Equal(t, "WS", rows[0].Transport)
	require.True(t, rows[0].Active)
	require.Equal(t, ms, *rows[0].FirstResponseMS)
	require.GreaterOrEqual(t, rows[0].ElapsedMS, ms+1000)
	require.False(t, rows[1].Active)
	require.Greater(t, rows[1].Sequence, rows[2].Sequence)
	long.finish()
	require.Len(t, ops.OAuthRequestLatencies(2), 5)
	require.False(t, ops.OAuthRequestLatencies(2)[0].Active)
	a.Type = AccountTypeAPIKey
	require.Nil(t, g.startOAuthWSTurn(ctx, a))
}

func TestOAuthRequestLatencyConcurrent(t *testing.T) {
	g := &OpenAIGatewayService{}
	ops := &OpsService{openAIGatewayService: g}
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Go(func() {
			r := g.startOAuthWSTurn(context.Background(), a)
			defer r.finish()
			r.firstResponse()
			_ = ops.OAuthRequestLatencies(2)
		})
	}
	wg.Wait()
	rows := ops.OAuthRequestLatencies(2)
	require.Len(t, rows, 5)
	for _, row := range rows {
		require.False(t, row.Active)
	}
}
