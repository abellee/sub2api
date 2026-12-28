package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	require.Equal(t, -1, routing(gateway.withMonitorRouting(ctx, &miss, "")).rank[1])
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

func TestQualityMonitorSaveRestoresGroupAndFollowers(t *testing.T) {
	ctx := t.Context()
	const token = "local-monitor-test-token-000000000000"
	owner, err := q.Open(ctx, filepath.Join(t.TempDir(), "quality.db"), token, "")
	require.NoError(t, err)
	defer owner.Close()
	api := httptest.NewServer(owner)
	defer api.Close()
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	g := openAIResetTestScheduler(0).service
	b := QualityBridge{url: api.URL, token: token, gateway: g, cache: cache}
	group, child, miss := int64(8), int64(9), int64(10)
	b.watch.sources = map[int64]int64{child: group, miss: group}
	save := func(path string, body any) q.Config {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		res, err := b.Do(ctx, http.MethodPut, q.Prefix+path, bytes.NewReader(raw))
		require.NoError(t, err)
		defer res.Body.Close()
		var result struct {
			Data    q.Config
			Message string
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&result))
		require.Equal(t, http.StatusOK, res.StatusCode, result.Message)
		return result.Data
	}
	var p q.MonitorPlan
	require.NoError(t, json.Unmarshal([]byte(`{"Group":8,"Enabled":true,"Model":"m","Protocol":"responses","Minutes":10}`), &p))
	p.Errors.Enabled = true
	p.Errors.Consecutive = 1
	p.Errors.KeepLast = false
	local := p
	local.Group = child
	cfg := q.Defaults()
	cfg.Monitors = []q.MonitorPlan{p, local}
	cfg = save("config", cfg)
	target := func(plan q.MonitorPlan, id int64) q.MonitorTarget {
		return q.MonitorTarget{Plan: plan, Target: q.Target{Point: q.Point{Group: plan.Group, Account: id, Model: plan.Model, Protocol: plan.Protocol}},
			Available: true, Members: []q.MonitorMember{{ID: id, Available: true}}}
	}
	targets := map[string]q.MonitorTarget{"a": target(p, 1), "b": target(p, 2), "c": target(p, 3), "local": target(local, 1)}
	u, err := b.exchangeMonitors(ctx, "monitors", q.MonitorBatch{Revision: cfg.Revision, Targets: targets, Slots: 4})
	require.NoError(t, err)
	require.Len(t, u.Jobs, 4)
	require.NoError(t, b.syncErrorPolicies(ctx, targets))
	begin := func(gid, id int64) *ErrorAttempt {
		t.Helper()
		a, ok := g.BeginErrorAttempt(ctx, &gid, &Account{ID: id, Concurrency: 2}, "")
		require.True(t, ok)
		require.NotNil(t, a)
		return a
	}
	pending := begin(group, 1)
	begin(child, 1).finish("503")
	begin(group, 2).finish("503")
	begin(group, 3).finish("503")
	require.NoError(t, cache.HSet(ctx, routeKey(group)+":3", "until", time.Now().Unix()-1).Err())
	trial := begin(group, 3)
	require.Equal(t, "1", cache.HGet(ctx, routeKey(group)+":3", "stage").Val())
	stop, cancel := context.WithCancel(ctx)
	defer cancel()
	keep, keepCancel := context.WithCancel(ctx)
	defer keepCancel()
	b.watch.workers = map[string]context.CancelFunc{u.Jobs[0].ID: cancel, u.Jobs[3].ID: keepCancel}
	bad := q.MonitorResult{Source: "a", Partial: true, Result: q.Result{ID: u.Jobs[0].ID, Candy: "wrong"}}
	_, err = b.exchangeMonitors(ctx, "monitor-result", bad)
	require.NoError(t, err)
	require.True(t, g.monitorStopped(&miss, 1))
	follower := openAIResetTestScheduler(0).service
	follower.loadMonitorActions(ctx, cache)
	require.True(t, follower.monitorStopped(&child, 1))
	off := p
	off.Enabled = false
	cfg = save("monitor", q.MonitorEdit{Group: group, Before: &p, Plan: &off})
	require.ErrorIs(t, stop.Err(), context.Canceled)
	require.NoError(t, keep.Err())
	// Late callbacks and a follower with an out-of-date policy cannot restart monitoring.
	pending.finish("503")
	trial.finish("503")
	a, allowed := follower.BeginErrorAttempt(ctx, &group, &Account{ID: 2, Concurrency: 2}, "")
	require.True(t, allowed)
	require.Nil(t, a)
	require.Empty(t, cache.Keys(ctx, routeKey(group)+"*").Val())
	follower.loadMonitorActions(ctx, cache)
	for _, gateway := range []*OpenAIGatewayService{g, follower} {
		require.Empty(t, gateway.AccountMonitorActions(1, []int64{group, child, miss}))
		require.Empty(t, gateway.groupErrorRouting(ctx, &group).rank)
		require.True(t, gateway.groupErrorRouting(ctx, &child).stopped(1))
	}
	_, err = b.exchangeMonitors(ctx, "monitor-result", bad)
	require.NoError(t, err)
	require.False(t, g.monitorStopped(&miss, 1))
	cfg.Monitors = nil
	save("config", cfg)
	require.ErrorIs(t, keep.Err(), context.Canceled)
	require.Empty(t, cache.Keys(ctx, routeKey(child)+"*").Val())
	follower.loadMonitorActions(ctx, cache)
	require.Empty(t, follower.groupErrorRouting(ctx, &child).rank)
}
