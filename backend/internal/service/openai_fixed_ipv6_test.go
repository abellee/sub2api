package service

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

type ipv6HTTPStub struct {
	HTTPUpstream
	calls int
	ip    string
}

func (h *ipv6HTTPStub) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	h.calls++
	h.ip = OAuthSourceIPv6(req.Context())
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
}

func TestOAuthIPv6Dispatch(t *testing.T) {
	upstream := &ipv6HTTPStub{}
	s := &OpenAIGatewayService{httpUpstream: upstream}
	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAIFixedIPv6Key: "2001:db8::1"}}
	ctx := context.Background()
	req := httptest.NewRequestWithContext(ctx, "GET", "https://example.test/", nil)
	stats := func() OAuthConnectionStats {
		return s.oauthConnections.snapshot(2, time.Now().Add(-5*time.Minute), time.Now().Add(time.Minute))
	}
	resp, err := s.doOpenAIUpstream(req, "", account)
	require.NoError(t, err)
	require.Equal(t, "2001:db8::1", upstream.ip)
	require.Equal(t, 1, stats().HTTP)
	_, err = io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Zero(t, stats().HTTP)
	_, err = s.doOpenAIUpstream(req, "http://proxy.test", account)
	require.ErrorIs(t, err, ErrOAuthIPv6Unavailable)
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, 1, stats().Failures)
	require.Equal(t, "unavailable", stats().LastFailure)
	other := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAIFixedIPv6Key: "2001:db8::2"}}
	resp, err = s.doOpenAIDirectHTTP(req, "", other)
	require.NoError(t, err)
	require.Equal(t, "2001:db8::2", upstream.ip)
	resp.Body.Close()
	require.Zero(t, s.oauthConnections.snapshot(3, time.Time{}, time.Now().Add(time.Minute)).Failures)
	account.Type = AccountTypeAPIKey
	resp, err = s.doOpenAIUpstream(req, "", account)
	require.NoError(t, err)
	resp.Body.Close()
	require.Empty(t, upstream.ip)
	require.Equal(t, 3, upstream.calls)
}

func TestOAuthIPv6PolicyValidation(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{}}
	require.NoError(t, a.validateOAuthIPv6())
	for _, v := range []any{1, nil, "", "127.0.0.1", "::ffff:127.0.0.1", "::", "::1", "fe80::1", "fc00::1", "ff02::1", "2001:db8::1/64"} {
		a.Extra[OpenAIFixedIPv6Key] = v
		require.Error(t, a.validateOAuthIPv6(), "%v", v)
	}
	a.Extra[OpenAIFixedIPv6Key] = " 2001:0db8::1 "
	require.NoError(t, a.validateOAuthIPv6())
	require.Equal(t, "2001:db8::1", a.Extra[OpenAIFixedIPv6Key])
	proxy := int64(1)
	a.ProxyID = &proxy
	require.Error(t, a.validateOAuthIPv6())
	a.ProxyID = nil
	a.Type = AccountTypeAPIKey
	require.Error(t, a.validateOAuthIPv6())
}

func TestOAuthIPv6WSCompatibility(t *testing.T) {
	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 4
	cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 4
	p := newOpenAIWSConnPool(cfg)
	defer p.Close()
	p.setClientDialerForTest(&openAIWSFakeDialer{})
	req := openAIWSAcquireRequest{Account: &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 4}, WSURL: "wss://example.test/"}
	acquire := func(ip string) string {
		ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), oauthSourceKey{}, ip), time.Second)
		defer cancel()
		l, err := p.Acquire(ctx, req)
		require.NoError(t, err)
		id := l.ConnID()
		l.Release()
		return id
	}
	a := acquire("2001:db8::1")
	require.Equal(t, a, acquire("2001:db8::1"))
	require.NotEqual(t, a, acquire("2001:db8::2"))
	require.NotEqual(t, a, acquire(""))
}

func TestOAuthIPv6StreamFailure(t *testing.T) {
	g := &OpenAIGatewayService{}
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	req := httptest.NewRequest(http.MethodGet, "https://example.test/", nil)
	send := func(*http.Request, string, *Account) (*http.Response, error) {
		reader, writer := io.Pipe()
		require.NoError(t, writer.CloseWithError(io.ErrUnexpectedEOF))
		return &http.Response{StatusCode: 200, Body: reader}, nil
	}
	resp, err := g.observeOAuthHTTP(req, "", a, send)
	require.NoError(t, err)
	_, err = io.ReadAll(resp.Body)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.NoError(t, resp.Body.Close())
	now := time.Now()
	stats := g.oauthConnections.snapshot(2, now.Add(-5*time.Minute), now.Add(time.Minute))
	require.Zero(t, stats.HTTP)
	require.Equal(t, "network", stats.LastFailure)
	require.Equal(t, 1, stats.Failures)
}

func TestOAuthIPv6Loopback(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback")
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "" {
			c, err := coderws.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			if r.URL.Path == "/interrupt" {
				return
			}
			_, _, _ = c.Read(r.Context())
			return
		}
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		_, _ = w.Write([]byte(host))
	}))
	require.NoError(t, srv.Listener.Close())
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DialContext: OAuthIPv6Dialer(net.Dialer{}, "::1")}}
	defer client.CloseIdleConnections()
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.NoError(t, err)
	require.Equal(t, "::1", string(raw))
	var mon oauthConnectionMonitor
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), oauthSourceKey{}, "::1"), 3*time.Second)
	defer cancel()
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	conn, _, _, err := mon.dial(ctx, newDefaultOpenAIWSClientDialer(), a, "ws"+strings.TrimPrefix(srv.URL, "http"), nil, "")
	require.NoError(t, err)
	stats := mon.snapshot(2, time.Time{}, time.Now())
	require.Equal(t, 1, stats.WebSockets)
	require.Equal(t, "::1", stats.LocalIP)
	_ = conn.Close()
	_ = conn.Close()
	require.Zero(t, mon.snapshot(2, time.Time{}, time.Now()).WebSockets)
	conn, _, _, err = mon.dial(ctx, newDefaultOpenAIWSClientDialer(), a, "ws"+strings.TrimPrefix(srv.URL, "http")+"/interrupt", nil, "")
	require.NoError(t, err)
	_, _, err = conn.(*coderOpenAIWSClientConn).ReadFrame(ctx)
	require.Error(t, err)
	_ = conn.Close()
	stats = mon.snapshot(2, time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	require.Zero(t, stats.WebSockets)
	require.Equal(t, 1, stats.Failures)
}

type ipv6StatsRepo struct{ AccountRepository }

func (ipv6StatsRepo) ListOpsAccountsForStats(context.Context, string, *int64) ([]Account, error) {
	return []Account{{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 7}}, nil
}

func TestOAuthIPv6Ops(t *testing.T) {
	g := &OpenAIGatewayService{}
	ops := &OpsService{accountRepo: ipv6StatsRepo{}, openAIGatewayService: g}
	ctx := context.Background()
	_, a, _ := g.oauthConnections.start(ctx, 2, true)
	for _, status := range []int{200, 400, 401, 403, 429, 503} {
		g.oauthConnections.result(a, status, nil)
	}
	g.oauthConnections.result(a, 0, context.Canceled)
	_, _, accounts, _, err := ops.GetConcurrencyStats(ctx, PlatformOpenAI, nil)
	require.NoError(t, err)
	require.NotNil(t, accounts[2].OAuth)
	require.Equal(t, 4, accounts[2].OAuth.Failures)
	evaluator := OpsAlertEvaluatorService{opsService: ops}
	end := time.Now().Truncate(time.Minute).Add(time.Minute)
	rule := &OpsAlertRule{MetricType: "openai_oauth_connection_failures"}
	value, ok := evaluator.computeRuleMetric(ctx, rule, nil, end.Add(-5*time.Minute), end, PlatformOpenAI, nil)
	require.True(t, ok)
	require.Equal(t, 4.0, value)
	value, ok = evaluator.computeRuleMetric(ctx, rule, nil, end, end.Add(time.Minute), PlatformOpenAI, nil)
	require.True(t, ok)
	require.Zero(t, value)
}

func TestOAuthIPv6StandaloneWithoutManager(t *testing.T) {
	t.Setenv("SUB2API_ROLE", "gateway")
	t.Setenv("SUB2API_IPV6_SOCKET", "")
	g := &OpenAIGatewayService{oauthIPv6: startOAuthIPv6Pool(nil, nil)}
	require.Nil(t, g.oauthIPv6)
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	_, _, err := g.bindOAuthIPv6(t.Context(), a, "")
	require.NoError(t, err)
	a.Extra = map[string]any{OpenAIIPv6PoolKey: oauthIPv6Config{Strategy: ipv6Key}}
	_, _, err = g.bindOAuthIPv6(t.Context(), a, "")
	require.ErrorIs(t, err, ErrOAuthIPv6Unavailable)
}
