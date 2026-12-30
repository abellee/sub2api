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
	g := New(r, true, func(_ context.Context, h http.Header) (int64, error) {
		if h.Get("Authorization") == "Bearer fixture" {
			return 2, nil
		}
		return 0, nil
	})
	return g, m
}
func decision(g *Runtime, method, path, key string) string {
	req := httptest.NewRequest("GET", "/_gateway_decide", nil)
	req.Header.Set("X-Trial-Path", path)
	req.Header.Set("X-Trial-Method", method)
	req.Header.Set("Authorization", key)
	w := httptest.NewRecorder()
	Decide(w, req, g.Cache, g.Lookup)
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
	require.Equal(t, Builtin, want())
	for _, bad := range []Policy{{Mode: Standalone}, {Mode: Wave}, {Mode: Canary, Percent: 5}, {Mode: Users, Users: []int64{2, 99}}} {
		require.ErrorIs(t, Switch(ctx, g.Cache, bad), ErrNotReady)
	}
	require.NoError(t, Switch(ctx, g.Cache, p))
	require.Equal(t, Standalone, want())
	require.Equal(t, Builtin, decision(g, "POST", "/v1/messages", ""))
	require.Equal(t, Builtin, decision(g, "GET", "/v1/responses", "Bearer fixture"))
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	handler := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-finish; close(done) }))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", nil))
	<-started
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
	require.Equal(t, Builtin, want())
	manual, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, "manual", manual.Reason)
	require.Empty(t, manual.Failures)
	require.EqualValues(t, 1, g.traffic.Snapshot().Active)
	close(finish)
	<-done
	require.NoError(t, Switch(ctx, g.Cache, p))
	m.FastForward(heartbeatTTL)
	require.Equal(t, Standalone, want())
	st, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.False(t, st.Ready)
	require.Equal(t, Users, st.Mode)
	require.Equal(t, "expired", st.Signal)
	require.ErrorIs(t, Switch(ctx, g.Cache, p), ErrNotReady)
	ready("two")
	require.Equal(t, Standalone, want())
	st, err = Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, Users, st.Mode)
	require.Equal(t, "expired", st.Signal)
	require.Zero(t, st.RolledBackAt)
	m.FastForward(heartbeatTTL)
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
	require.Equal(t, Builtin, want())
	st, err = Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, "expired", st.Warning)
	require.Equal(t, "manual", st.Reason)
	require.NoError(t, m.Set(policyKey, "broken"))
	require.Empty(t, want())
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
}
func TestTripAndRearm(t *testing.T) {
	g, _ := testRuntime(t)
	g.Build = &Build{Version: "v1", Commit: "abc123"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); g.Run(ctx, func(context.Context) *Failure { return nil }) }()
	p := Policy{Mode: Users, Users: []int64{2}}
	require.Eventually(t, func() bool {
		return Switch(ctx, g.Cache, p) == nil && decision(g, "GET", "/v1/models", "Bearer fixture") == Standalone
	}, time.Second, 10*time.Millisecond)
	live, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, g.Build, live.Build)
	for range 8 {
		g.Observe(&Failure{Status: 503})
		g.Observe(nil)
	}
	require.Equal(t, Standalone, decision(g, "GET", "/v1/models", "Bearer fixture"))
	for n := range 5 {
		g.Observe(&Failure{RequestID: "req", Status: 502, Code: "bad_gateway", Raw: "local failure", At: int64(n + 1)})
	}
	require.Equal(t, Standalone, decision(g, "GET", "/v1/models", "Bearer fixture"))
	require.Eventually(t, func() bool {
		st, e := Current(ctx, g.Cache)
		return e == nil && st.Ready && st.Mode == Users && st.Warning == "local_errors" && st.WarnedAt > 0 && st.RolledBackAt == 0 && len(st.Failures) == 5 && st.Failures[4].At == 5
	}, time.Second, 10*time.Millisecond)
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
	manual, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, "manual", manual.Reason)
	require.Equal(t, "local_errors", manual.Warning)
	require.Len(t, manual.Failures, 5)
	require.NotZero(t, manual.RolledBackAt)
	require.NoError(t, Switch(ctx, g.Cache, p))
	active, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Empty(t, active.Reason)
	require.Empty(t, active.Warning)
	require.Empty(t, active.Failures)
	conflict := Failure{RequestID: "client:fixture", Code: "usage_billing_request_conflict", Raw: "fingerprint conflict"}
	g.Trip("billing_conflict", conflict)
	cancel()
	<-done
	st, err := Current(t.Context(), g.Cache)
	require.NoError(t, err)
	require.False(t, st.Ready)
	require.Equal(t, "billing_conflict", st.Warning)
	require.Equal(t, Users, st.Mode)
	require.Zero(t, st.RolledBackAt)
	require.Equal(t, []Failure{conflict}, st.Failures)
	require.Equal(t, Standalone, decision(g, "GET", "/v1/models", "Bearer fixture"))
}
func TestGatewayTrialHealthWarning(t *testing.T) {
	g, m := testRuntime(t)
	ctx := t.Context()
	ready, _ := json.Marshal(heartbeat{Epoch: "new", Restricted: true})
	require.NoError(t, m.Set(heartbeatKey, string(ready)))
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Users, Users: []int64{2}}))
	b := warning{epoch: "old", Alert: Alert{Warning: "health_failed", WarnedAt: time.Now().UnixMilli()}, failures: []Failure{{Code: "database_ping", Raw: "connection refused"}}}
	require.NoError(t, b.save(ctx, g.Cache))
	active, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, Users, active.Mode)
	require.Empty(t, active.Warning)
	b.epoch = "new"
	require.NoError(t, b.save(ctx, g.Cache))
	require.NoError(t, m.Set(heartbeatKey, string(ready)))
	st, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, Users, st.Mode)
	require.Equal(t, b.Alert, st.Alert)
	require.Equal(t, b.failures, st.Failures)
}

func TestGatewayTrialWaveBoundaries(t *testing.T) {
	s := selection{StartedAt: 123456789}
	for i, percent := range []int{5, 10, 25, 50, 100} {
		start := s.StartedAt + int64(i)*300000
		w := s.waveAt(start)
		require.Equal(t, i+1, w.Step)
		require.Equal(t, percent, w.Steps[w.Step-1])
		if percent < 100 {
			require.Equal(t, start+300000, w.NextAt)
			require.Equal(t, w, s.waveAt(w.NextAt-1))
		} else {
			require.Zero(t, w.NextAt)
			require.Equal(t, w, s.waveAt(start+86400000))
		}
	}
}

func TestGatewayTrialWaveRouting(t *testing.T) {
	g, m := testRuntime(t)
	g.Restricted = false
	ctx := t.Context()
	g.epoch.Store("one")
	p := Policy{Mode: Wave}
	require.NoError(t, m.Set(heartbeatKey, `{"Epoch":"one"}`))
	require.ErrorIs(t, Switch(ctx, g.Cache, p), ErrNotReady)
	require.NoError(t, m.Set(heartbeatKey, `{"Epoch":"one","SupportsWave":true,"Restricted":true}`))
	require.ErrorIs(t, Switch(ctx, g.Cache, p), ErrNotReady)
	require.NoError(t, m.Set(heartbeatKey, `{"Epoch":"one","SupportsWave":true}`))
	require.NoError(t, Switch(ctx, g.Cache, p))
	s, _, err := read(ctx, g.Cache)
	require.NoError(t, err)
	require.Positive(t, s.StartedAt)
	started := s.StartedAt
	want := func() string { return decision(g, "GET", "/v1/models", "Bearer fixture") }
	for i, percent := range []int{5, 10, 25, 50, 100} {
		s.StartedAt = started - int64(i)*300000
		raw, _ := json.Marshal(s)
		require.NoError(t, m.Set(policyKey, string(raw)))
		require.NoError(t, Switch(ctx, g.Cache, p))
		st, err := Current(ctx, g.Cache)
		require.NoError(t, err)
		require.Equal(t, Wave, st.Mode)
		require.Equal(t, percent, st.Percent)
		require.Equal(t, i+1, st.Wave.Step)
		require.Equal(t, Policy{Mode: Canary, Percent: percent}.Select(2), want() == Standalone)
		require.Equal(t, percent == 100, decision(g, "GET", "/v1/models", "") == Standalone)
		require.Equal(t, Builtin, decision(g, "POST", "/v1/images/generations", "Bearer fixture"))
	}
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
	require.Equal(t, Builtin, want())
	require.NoError(t, Switch(ctx, g.Cache, p))
	st, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, 1, st.Wave.Step)
	require.NoError(t, m.Set(heartbeatKey, `{"Epoch":"two","SupportsWave":true}`))
	g.epoch.Store("two")
	st, err = Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, "expired", st.Signal)
	require.Equal(t, Wave, st.Mode)
	require.Equal(t, 1, st.Wave.Step)
	require.Equal(t, Policy{Mode: Canary, Percent: 5}.Select(2), want() == Standalone)
	require.NoError(t, Switch(ctx, g.Cache, p))
	s, _, err = read(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, "one", s.Epoch)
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
	require.Zero(t, g.traffic.Snapshot().Total)
}

func TestTrafficMinuteAndActive(t *testing.T) {
	var tr Traffic
	for _, path := range []string{"/_gateway_decide", "/health", "/v1/responses", "/v1/images/generations", "/api/v1/admin/gateway-trial"} {
		require.False(t, tr.Begin("GET", path))
	}
	require.True(t, tr.Begin("POST", "/v1/messages"))
	require.True(t, tr.Begin("GET", "/v1/models"))
	tr.Finish()
	require.Equal(t, TrafficSnapshot{Active: 1, Total: 2, LastMinute: 2}, tr.Snapshot())
	require.Equal(t, TrafficSnapshot{Active: 1, Total: 2}, tr.snapshotAt(time.Now().Unix()+60))
	tr.Finish()
	require.Zero(t, tr.Snapshot().Active)
}

func TestUnrestrictedRoutingAndCounters(t *testing.T) {
	g, _ := testRuntime(t)
	g.Restricted = false
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	g.Wrap(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/models", nil))
	go func() { defer close(done); g.Run(ctx, func(context.Context) *Failure { return nil }) }()
	require.Eventually(t, func() bool {
		s, e := Current(ctx, g.Cache)
		return e == nil && s.Ready && !s.Restricted && s.Mode == Builtin && s.Active == 0 && s.Total == 1 && s.LastMinute != nil && *s.LastMinute == 1
	}, time.Second, 10*time.Millisecond)
	for _, p := range []Policy{{Mode: Users, Users: []int64{2}}, {Mode: Canary, Percent: 5}, {Mode: Canary, Percent: 99}, {Mode: Standalone}, {Mode: Builtin}} {
		require.NoError(t, Switch(ctx, g.Cache, p))
		require.Equal(t, p.Select(2), decision(g, "GET", "/v1/models", "Bearer fixture") == Standalone)
		require.Equal(t, Builtin, decision(g, "GET", "/v1/responses", "Bearer fixture"))
		require.Equal(t, Builtin, decision(g, "POST", "/v1/images/generations", "Bearer fixture"))
	}
	require.EqualValues(t, 1, g.traffic.Snapshot().Total)
}

func TestLegacyRollbackDetailsPreserved(t *testing.T) {
	g, m := testRuntime(t)
	ctx := t.Context()
	require.NoError(t, m.Set(policyKey, `{"mode":"builtin","reason":"local_errors","rolled_back_at":123}`))
	require.NoError(t, m.Set(failuresKey, `[{"status":503,"request_id":"req"}]`))
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Builtin}))
	st, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, "local_errors", st.Reason)
	require.EqualValues(t, 123, st.RolledBackAt)
	require.Empty(t, st.Warning)
	require.Len(t, st.Failures, 1)
	require.Equal(t, 503, st.Failures[0].Status)
}

func TestGatewayDecisionErrorsNeverSelectBuiltin(t *testing.T) {
	g, m := testRuntime(t)
	ctx := t.Context()
	require.NoError(t, m.Set(heartbeatKey, `{"Epoch":"one"}`))
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Users, Users: []int64{2}}))
	req := httptest.NewRequest("GET", "/_gateway_decide", nil)
	req.Header.Set("X-Trial-Method", "GET")
	req.Header.Set("X-Trial-Path", "/v1/models")
	check := func() {
		w := httptest.NewRecorder()
		Decide(w, req, g.Cache, g.Lookup)
		require.Equal(t, http.StatusServiceUnavailable, w.Code)
		require.Empty(t, w.Header().Get("X-Trial-Decision"))
	}
	g.Lookup = func(context.Context, http.Header) (int64, error) { return 0, context.DeadlineExceeded }
	check()
	require.NoError(t, Switch(ctx, g.Cache, Policy{Mode: Standalone}))
	require.NoError(t, m.Set(heartbeatKey, `{"Epoch":"two","Restricted":true}`))
	check()
	st, err := Current(ctx, g.Cache)
	require.NoError(t, err)
	require.Equal(t, Standalone, st.Mode)
	require.Equal(t, "scope_changed", st.Signal)
	require.NoError(t, m.Set(policyKey, "broken"))
	check()
}

func TestHealthProbeFailureDoesNotSwitch(t *testing.T) {
	g, m := testRuntime(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() {
		defer close(done)
		first := true
		g.Run(ctx, func(context.Context) *Failure {
			if first {
				first = false
				return nil
			}
			return &Failure{Code: "database_ping", Raw: "database offline"}
		})
	}()
	require.Eventually(t, func() bool {
		return Switch(ctx, g.Cache, Policy{Mode: Users, Users: []int64{2}}) == nil
	}, time.Second, 10*time.Millisecond)
	m.FastForward(heartbeatTTL)
	require.Eventually(t, func() bool {
		st, err := Current(ctx, g.Cache)
		return err == nil && !st.Ready && st.Mode == Users && st.Warning == "health_failed" && len(st.Failures) == 1 && st.Failures[0].Code == "database_ping"
	}, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, Standalone, decision(g, "GET", "/v1/models", "Bearer fixture"))
}
