package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestQualityMonitorIsolationGroups(t *testing.T) {
	ctx := context.Background()
	source, isolated, miss, other := int64(8), int64(9), int64(10), int64(11)
	a := Account{ID: 1, GroupIDs: []int64{source, isolated, miss, other}, Groups: []*Group{
		{ID: source}, {ID: isolated, SyncIsolationSourceGroupID: source},
		{ID: miss, SyncIsolationSourceGroupID: source, CacheMissIsolationChild: true}, {ID: other, Name: "Unrelated [无缓]"},
	}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1}
	sources := monitorGroupSources([]*Account{&a})
	require.Equal(t, map[int64]int64{isolated: source, miss: source}, sources)
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actions := q.MonitorActions{isolated: {1: q.MonitorLow, 2: q.MonitorStop}}
		if r.URL.Path == "/internal/monitor-result" {
			actions[source] = map[int64]string{1: q.MonitorStop, 2: q.MonitorLow}
		}
		trials := q.TrialGroups{}
		if r.URL.Path == "/internal/monitors" {
			actions[source] = map[int64]string{1: q.MonitorTrial}
			trials[source] = []q.TrialSource{{Accounts: []int64{1}, Weight: 4}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Data": q.MonitorUpdate{Actions: actions, Trials: trials}})
	}))
	defer server.Close()
	b := QualityBridge{url: server.URL, token: "local-monitor-test-token-000000000000", gateway: openAIResetTestScheduler(0).service, cache: cache}
	b.watch.sources = sources
	_, err := b.exchangeMonitors(ctx, "monitor-result", q.MonitorResult{})
	require.NoError(t, err)
	g := openAIResetTestScheduler(0).service
	g.loadMonitorActions(ctx, cache)
	require.Equal(t, source, g.monitorSourceGroup(ctx, &miss))
	require.Equal(t, map[int64]string{source: q.MonitorStop, isolated: q.MonitorStop, miss: q.MonitorStop}, g.AccountMonitorActions(1, a.GroupIDs))
	require.True(t, g.monitorStopped(&isolated, 2))
	require.True(t, g.monitorLow(&miss, 2))
	require.True(t, g.monitorLow(&source, 2))
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{"bound": a.ID}}
	for _, id := range []int64{isolated, miss} {
		for _, hash := range []string{"bound", ""} {
			_, err := g.SelectAccountForModel(ctx, &id, hash, "gpt-5")
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
		}
		_, allowed := g.BeginErrorAttempt(ctx, &id, &a, "")
		require.False(t, allowed, "a quality stop while queued must work without an error policy")
	}
	_, err = g.SelectAccountForModel(ctx, &other, "", "gpt-5")
	require.NoError(t, err)
	_, err = b.exchangeMonitors(ctx, "monitor-traffic", q.TrafficBatch{})
	require.NoError(t, err)
	g.loadMonitorActions(ctx, cache)
	require.Equal(t, map[int64]string{isolated: q.MonitorLow}, g.AccountMonitorActions(1, a.GroupIDs))
	require.True(t, g.monitorStopped(&isolated, 2))
	_, err = b.exchangeMonitors(ctx, "monitors", q.MonitorBatch{})
	require.NoError(t, err)
	g.loadMonitorActions(ctx, cache)
	require.Equal(t, []q.TrialSource{{Accounts: []int64{1}, Weight: 4}}, g.monitors.Load().trials[source])
	require.Equal(t, q.MonitorTrial, g.groupActions(&isolated)[1])
	// First request after automatic creation, before the next membership refresh.
	g.installMonitorActions(q.MonitorActions{source: {1: q.MonitorStop}}, nil, nil)
	auth := context.WithValue(ctx, ctxkey.Group, a.Groups[2])
	_, err = g.SelectAccountForModel(auth, &other, "", "gpt-5")
	require.NoError(t, err)
	_, err = g.SelectAccountForModel(auth, &miss, "", "gpt-5")
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
}

func TestGroupErrorIsolationGroups(t *testing.T) {
	ctx := context.Background()
	source, isolated, miss, other := int64(8), int64(9), int64(10), int64(11)
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	g := openAIResetTestScheduler(0).service
	b := QualityBridge{gateway: g, cache: cache}
	p := q.DefaultErrorPolicy()
	p.Enabled = true
	p.Consecutive = 1
	target := func(id int64) q.MonitorTarget {
		return q.MonitorTarget{Target: q.Target{Point: q.Point{Group: id}}, Plan: q.MonitorPlan{Group: id, Enabled: true, Errors: p}, Members: []q.MonitorMember{{ID: 1, Available: true}, {ID: 2, Available: true}}}
	}
	require.NoError(t, b.syncErrorPolicies(ctx, map[string]q.MonitorTarget{"source": target(source), "local": target(isolated)}))
	gateway := openAIResetTestScheduler(0).service
	gateway.loadErrorPolicies(ctx, cache)
	gateway.installMonitorActions(nil, map[int64]int64{isolated: source, miss: source}, nil)
	a := &Account{ID: 1, GroupIDs: []int64{source, isolated, miss, other}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 10}
	gateway.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{*a}}
	gateway.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{"bound": 1}}
	begin := func(group int64) *ErrorAttempt {
		t.Helper()
		attempt, ok := gateway.BeginErrorAttempt(ctx, &group, a, "")
		require.True(t, ok)
		return attempt
	}
	block := func(group int64) {
		t.Helper()
		_, ok := gateway.BeginErrorAttempt(ctx, &group, a, "")
		require.False(t, ok)
	}
	reset := func(group int64) {
		t.Helper()
		_, err := b.ErrorStats(ctx, group, a.ID)
		require.NoError(t, err)
	}
	require.Nil(t, begin(miss))
	begin(isolated).finish("503")
	block(isolated)
	require.Nil(t, begin(miss))
	require.Zero(t, cache.HLen(ctx, routeKey(source)).Val())
	reset(isolated)
	begin(source).finish("503")
	for _, id := range []int64{isolated, miss} {
		require.True(t, routing(gateway.withMonitorRouting(ctx, &id, "")).stopped(1))
		_, err := gateway.SelectAccountForModel(ctx, &id, "bound", "gpt-5")
		require.ErrorIs(t, err, ErrNoAvailableAccounts)
		block(id)
	}
	require.Zero(t, cache.ZCard(ctx, routeKey(isolated)+":1:active").Val())
	require.Nil(t, begin(other))
	// Advance through cooldown without sleeping. A trial consumes the same slot on all three routes.
	require.NoError(t, cache.HSet(ctx, routeKey(source)+":1", "until", time.Now().Unix()-1).Err())
	_, err := b.ErrorStats(ctx, source, 0)
	require.NoError(t, err)
	require.True(t, routing(gateway.withMonitorRouting(ctx, &miss, "")).trial)
	media := begin(isolated)
	block(miss)
	block(source)
	g.FinishMediaAttempt(isolated, 1, media.Token(), true, 200)
	g.FinishMediaAttempt(isolated, 1, media.Token(), true, 200)
	require.Equal(t, int64(1), cache.LLen(ctx, routeKey(source)+":1:results").Val())
	require.Equal(t, int64(1), cache.ZCard(ctx, routeKey(isolated)+":1:total").Val())
	require.Equal(t, 100, routing(gateway.withMonitorRouting(ctx, &miss, "")).rank[1])
	begin(miss).finish("503")
	block(source)
	block(isolated)
	reset(source)
	require.Nil(t, begin(miss))
	begin(isolated).finish("503")
	begin(source).finish("503")
	reset(source)
	block(isolated)
	require.Nil(t, begin(miss))
}
