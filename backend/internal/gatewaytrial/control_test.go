package gatewaytrial

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func testRuntime(t *testing.T) (*Runtime, *miniredis.Miniredis) {
	t.Helper()
	m := miniredis.RunT(t)
	r := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { r.Close() })
	g := New(r, true, func(_ context.Context, h http.Header) int64 {
		if h.Get("Authorization") == "Bearer fixture" {
			return 2
		}
		return 0
	})
	return g, m
}
func decision(g *Runtime, method, path, key string) string {
	req := httptest.NewRequest("GET", "/_gateway_decide", nil)
	req.Header.Set("X-Trial-Path", path)
	req.Header.Set("X-Trial-Method", method)
	req.Header.Set("Authorization", key)
	w := httptest.NewRecorder()
	g.Decide(w, req)
	return w.Header().Get("X-Trial-Decision")
}
func TestEmergencyRollback(t *testing.T) {
	g, m := testRuntime(t)
	ctx := t.Context()
	p := Policy{Mode: Users, Users: []int64{2}}
	want := func() string { return decision(g, "POST", "/v1/responses", "Bearer fixture") }
	ready := func(epoch string) {
		raw, _ := json.Marshal(heartbeat{Epoch: epoch, Restricted: true})
		require.NoError(t, g.Cache.Set(ctx, heartbeatKey, raw, heartbeatTTL).Err())
		g.epoch.Store(epoch)
	}
	require.ErrorIs(t, Switch(ctx, g.Cache, p), ErrNotReady)
	ready("one")
	require.Empty(t, want())
	for _, bad := range []Policy{{Mode: Standalone}, {Mode: Canary, Percent: 5}, {Mode: Users, Users: []int64{2, 99}}} {
		require.ErrorIs(t, Switch(ctx, g.Cache, bad), ErrNotReady)
	}
	require.NoError(t, Switch(ctx, g.Cache, p))
	require.Equal(t, Standalone, want())
	require.Empty(t, decision(g, "POST", "/v1/messages", ""))
	require.Empty(t, decision(g, "GET", "/v1/responses", "Bearer fixture"))
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	handler := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-finish; close(done) }))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", nil))
	<-started
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
	require.Empty(t, want())
	require.EqualValues(t, 1, g.active.Load())
	close(finish)
	<-done
	require.NoError(t, Switch(ctx, g.Cache, p))
	m.FastForward(heartbeatTTL)
	require.Empty(t, want())
	ready("two")
	require.Empty(t, want())
	st, e := Current(ctx, g.Cache)
	require.NoError(t, e)
	require.Equal(t, Builtin, st.Mode)
	require.Equal(t, "expired", st.Reason)
	require.NoError(t, m.Set(policyKey, "broken"))
	require.Empty(t, want())
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
}
func TestTripAndRearm(t *testing.T) {
	g, _ := testRuntime(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); g.Run(ctx, func(context.Context) error { return nil }) }()
	g.Trip("start")
	p := Policy{Mode: Users, Users: []int64{2}}
	require.Eventually(t, func() bool {
		return Switch(ctx, g.Cache, p) == nil && decision(g, "GET", "/v1/models", "Bearer fixture") == Standalone
	}, time.Second, 10*time.Millisecond)
	for range 8 {
		g.Observe(503, true)
		g.Observe(429, false)
	}
	require.Equal(t, Standalone, decision(g, "GET", "/v1/models", "Bearer fixture"))
	for range 5 {
		g.Observe(502, false)
	}
	require.Empty(t, decision(g, "GET", "/v1/models", "Bearer fixture"))
	require.Eventually(t, func() bool {
		st, e := Current(ctx, g.Cache)
		return e == nil && st.Mode == Builtin && st.Reason == "local_errors"
	}, time.Second, 10*time.Millisecond)
	require.NoError(t, Switch(ctx, g.Cache, p))
	g.Trip("billing_conflict")
	cancel()
	<-done
	st, err := Current(t.Context(), g.Cache)
	require.NoError(t, err)
	require.False(t, st.Ready)
	require.Empty(t, decision(g, "GET", "/v1/models", "Bearer fixture"))
}
func TestStableCanaryAndScope(t *testing.T) {
	p := Policy{Mode: Canary, Percent: 20}
	var n int
	for id := int64(1); id <= 10000; id++ {
		if p.Select(id) {
			n++
			require.True(t, Policy{Mode: Canary, Percent: 50}.Select(id))
		}
	}
	require.InDelta(t, 2000, n, 150)
	for _, p := range []Policy{{Mode: "other"}, {Mode: Users}, {Mode: Canary, Percent: 100}, {Mode: Users, Users: []int64{-1}}, {Mode: Standalone, Percent: 4}} {
		require.False(t, p.valid())
	}
	g, _ := testRuntime(t)
	for _, path := range []string{"/api/v1/admin/users", "/v1/images/generations", "/v1/realtime", "/internal/media/settle", "/v1/responses/compact"} {
		w := httptest.NewRecorder()
		g.Wrap(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		require.Equal(t, 404, w.Code)
	}
	require.Zero(t, g.total.Load())
}
