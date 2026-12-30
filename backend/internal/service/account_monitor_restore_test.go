package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestMonitorTemporaryRestoreGatewayExpiry(t *testing.T) {
	ctx := t.Context()
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	b := QualityBridge{gateway: &OpenAIGatewayService{}, cache: cache}
	b.watch.sources = map[int64]int64{9: 8, 10: 8}
	now := time.Now().Unix()
	u := q.MonitorUpdate{
		Actions:        q.MonitorActions{8: {1: q.MonitorStop, 2: q.MonitorStop, 3: q.MonitorTrial}, 9: {1: q.MonitorLow, 2: q.MonitorLow}, 11: {1: q.MonitorStop}},
		TemporaryUntil: map[int64]map[int64]int64{8: {1: now + 60, 3: now + 120}, 9: {2: now + 120}},
	}
	b.applyMonitorUpdate(ctx, u, true)
	follower := &OpenAIGatewayService{}
	require.NoError(t, follower.loadMonitorActions(ctx, cache))
	for _, g := range []*OpenAIGatewayService{b.gateway, follower} {
		require.Equal(t, map[int64]string{9: q.MonitorLow, 11: q.MonitorStop}, g.AccountMonitorActions(1, []int64{8, 9, 10, 11}))
		require.Equal(t, map[int64]string{8: q.MonitorStop, 9: q.MonitorStop, 10: q.MonitorStop}, g.AccountMonitorActions(2, []int64{8, 9, 10}))
		require.Empty(t, g.AccountMonitorActions(3, []int64{8, 9, 10}))
		partial := g.currentMonitors().at(now + 60)
		require.Equal(t, q.MonitorStop, partial.actions[9][1])
		require.Empty(t, partial.actions[8][3])
		require.Equal(t, now+120, partial.nextExpiry)
		require.Equal(t, q.MonitorTrial, partial.at(now + 120).actions[10][3])
		// A stale snapshot must expire on the request path without a new sync.
		old := g.currentMonitors()
		g.monitors.Store(newMonitorSnapshot(q.MonitorUpdate{Actions: u.Actions, TemporaryUntil: map[int64]map[int64]int64{8: {1: now - 1}}}, old.sources).at(now - 120))
		group := int64(8)
		_, allowed := g.BeginErrorAttempt(ctx, &group, &Account{ID: 1}, "")
		require.False(t, allowed)
	}
}

func TestMonitorTemporaryRestoreErrorTraffic(t *testing.T) {
	ctx := t.Context()
	const token = "local-monitor-test-token-000000000000"
	owner, err := q.Open(ctx, filepath.Join(t.TempDir(), "quality.db"), token, "")
	require.NoError(t, err)
	defer owner.Close()
	api := httptest.NewServer(owner)
	defer api.Close()
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	g := &OpenAIGatewayService{}
	b := QualityBridge{url: api.URL, token: token, gateway: g, cache: cache}
	group, child := int64(8), int64(9)
	b.watch.sources = map[int64]int64{child: group}
	var p q.MonitorPlan
	require.NoError(t, json.Unmarshal([]byte(`{"Group":8,"Enabled":true,"Model":"m","Protocol":"responses","Minutes":10}`), &p))
	p.Errors.Enabled, p.Errors.Consecutive, p.Errors.KeepLast = true, 1, false
	cfg := q.Defaults()
	cfg.Monitors = []q.MonitorPlan{p}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	res, err := b.Do(ctx, http.MethodPut, q.Prefix+"config", bytes.NewReader(raw))
	require.NoError(t, err)
	defer res.Body.Close()
	var saved struct{ Data q.Config }
	require.NoError(t, json.NewDecoder(res.Body).Decode(&saved))
	require.Equal(t, 200, res.StatusCode)
	targets := map[string]q.MonitorTarget{"a": {Plan: p, Target: q.Target{Point: q.Point{Group: group, Account: 1}}, Members: []q.MonitorMember{{ID: 1, Available: true}, {ID: 2, Available: true}}}}
	_, err = b.exchangeMonitors(ctx, "monitors", q.MonitorBatch{Revision: saved.Data.Revision, Targets: targets})
	require.NoError(t, err)
	require.NoError(t, b.syncErrorPolicies(ctx, targets))
	a := &Account{ID: 2, Concurrency: 10}
	begin := func(gw *OpenAIGatewayService, gid int64) *ErrorAttempt {
		t.Helper()
		attempt, ok := gw.BeginErrorAttempt(ctx, &gid, a, "")
		require.True(t, ok)
		require.NotNil(t, attempt)
		return attempt
	}
	_, err = b.RestoreMonitor(ctx, group, 1, 2)
	require.Error(t, err)
	begin(g, group).finish("503")
	_, ok := g.BeginErrorAttempt(ctx, &group, a, "")
	require.False(t, ok)
	until, err := b.RestoreMonitor(ctx, group, 2, 5)
	require.NoError(t, err)
	require.InDelta(t, time.Now().Unix()+300, until, 2)
	follower := &OpenAIGatewayService{}
	require.NoError(t, follower.loadMonitorActions(ctx, cache))
	require.False(t, routing(follower.withMonitorRouting(ctx, &child, "")).stopped(2))
	begin(follower, child).finish("503")
	begin(g, group).finish("ok")
	rows, err := b.ErrorStats(ctx, group, 0)
	require.NoError(t, err)
	var stats struct{ Stage, Total, Failed int }
	require.NoError(t, json.Unmarshal(rows[2], &stats))
	require.Equal(t, -1, stats.Stage)
	require.Equal(t, 3, stats.Total)
	require.Equal(t, 2, stats.Failed)
	// Recovery still advances, without enforcing reduced concurrency.
	require.NoError(t, cache.HSet(ctx, routeKey(group)+":2", "until", time.Now().Unix()-1).Err())
	first := begin(follower, child)
	second := begin(g, group)
	first.finish("ok")
	second.finish("503")
	require.Equal(t, "-1", cache.HGet(ctx, routeKey(group)+":2", "stage").Val())
	begin(g, group).finish("ok")
	g.monitors.Store(g.currentMonitors().at(until))
	require.True(t, routing(g.withMonitorRouting(ctx, &child, "")).stopped(2))
	_, ok = g.BeginErrorAttempt(ctx, &child, a, "")
	require.False(t, ok)
}
