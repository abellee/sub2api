package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/stretchr/testify/require"
)

func TestQualityMonitorDeduplicatesGroup(t *testing.T) {
	p := q.MonitorPlan{Group: 8, Enabled: true, Model: "gpt-5", Protocol: "responses", Minutes: 10, CacheMin: 70}
	makeAccount := func(id int64, base, key string) *Account {
		return &Account{ID: id, GroupIDs: []int64{8, 9}, Status: StatusActive, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Credentials: map[string]any{"base_url": base, "api_key": key}}
	}
	a := makeAccount(1, "https://Provider.invalid:443/v1/", "test-private")
	b := makeAccount(2, "https://provider.invalid", "test-private")
	b.Schedulable = true
	c := makeAccount(3, "https://provider.invalid", "other")
	d := makeAccount(4, "https://provider.invalid/Path", "other")
	unbound := makeAccount(5, "https://provider.invalid", "test-private")
	unbound.GroupIDs = []int64{9}
	e := makeAccount(6, "https://provider.invalid", "test-private")
	e.Type = AccountTypeOAuth
	targets, pool := monitorTargets(nil, "local", []q.MonitorPlan{p}, []*Account{b, c, d, a, unbound, e})
	require.Len(t, targets, 4)
	require.Len(t, pool, 3)
	for k, target := range targets {
		if target.Account == 1 {
			require.Same(t, a, pool[k])
			require.True(t, target.Available)
			require.Len(t, target.Members, 2)
			require.Equal(t, int64(2), target.Members[1].ID)
		} else {
			require.False(t, target.Available)
		}
	}
	raw, err := json.Marshal(targets)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "test-private")
	require.NotContains(t, string(raw), "provider.invalid")
}
func TestQualityMonitorGroupIsolationAndFallback(t *testing.T) {
	s := openAIResetTestScheduler(0)
	g := s.service
	one, two := int64(8), int64(9)
	a, b := &Account{ID: 1, Priority: 1, Schedulable: true}, &Account{ID: 2, Priority: 12, Schedulable: true}
	g.installMonitorActions((q.MonitorActions{one: {1: q.MonitorStop}}), nil)
	require.True(t, g.monitorStopped(&one, 1))
	require.False(t, g.monitorStopped(&two, 1))
	require.False(t, g.monitorStopped(nil, 1))
	_, reason := s.isAccountRequestCompatibleReason(context.Background(), a, OpenAIAccountScheduleRequest{GroupID: &one})
	require.Equal(t, "runtime_blocked", reason)
	g.installMonitorActions((q.MonitorActions{one: {1: q.MonitorLow}}), nil)
	req := OpenAIAccountScheduleRequest{GroupID: &one, StickyWeighted: true, StickyAccountID: 1}
	plan := openAIAccountLoadPlan{topK: 1, candidates: []openAIAccountCandidateScore{{account: a, score: 99}, {account: b, score: 1}}}
	order := s.buildOpenAISelectionOrder(req, plan)
	require.Len(t, order, 2)
	require.Same(t, b, order[0].account)
	require.Same(t, a, order[1].account)
	req.GroupID = &two
	require.Same(t, a, s.buildOpenAISelectionOrder(req, plan)[0].account)
	legacy := []*Account{a, b}
	monitorOrder(g.groupActions(&one), legacy, func(a *Account) int64 { return a.ID })
	require.Same(t, b, legacy[0])
	a.Priority = 4
	a.Schedulable = false
	g.installMonitorActions((nil), nil)
	require.False(t, g.monitorLow(&one, 1))
	require.Equal(t, 4, a.Priority)
	require.False(t, a.Schedulable)
}
func TestQualityMonitorAccountListAndSelection(t *testing.T) {
	g := openAIResetTestScheduler(0).service
	ctx := context.Background()
	one, two := int64(8), int64(9)
	a := Account{ID: 1, GroupIDs: []int64{one, two}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1}
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{"bound": a.ID}}
	g.installMonitorActions((q.MonitorActions{one: {1: q.MonitorStop}, two: {1: q.MonitorLow}, 10: {1: q.MonitorStop}}), nil)
	require.Equal(t, map[int64]string{one: "stop", two: "low"}, g.AccountMonitorActions(a.ID, a.GroupIDs))
	require.Empty(t, g.AccountMonitorActions(2, a.GroupIDs))
	for _, session := range []string{"bound", ""} {
		got, err := g.SelectAccountForModel(ctx, &one, session, "gpt-5.1")
		require.ErrorIs(t, err, ErrNoAvailableAccounts)
		require.Nil(t, got)
	}
	got, err := g.SelectAccountForModel(ctx, &two, "", "gpt-5.1")
	require.NoError(t, err)
	require.Equal(t, a.ID, got.ID)
	g.installMonitorActions((nil), nil)
	require.Empty(t, g.AccountMonitorActions(a.ID, a.GroupIDs))
	got, err = g.SelectAccountForModel(ctx, &one, "", "gpt-5.1")
	require.NoError(t, err)
	require.True(t, got.Schedulable)
}

func TestQualityMonitorPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TEMP TABLE usage_logs(id serial,account_id bigint,group_id bigint,session_id text,api_key_id bigint default 2,model text default 'm',inbound_endpoint text default '/v1/responses',first_token_ms int default 100,output_tokens int default 20,created_at timestamptz,input_tokens int,cache_read_tokens int,cache_creation_tokens int default 0,image_count int,video_count int);
 INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens) VALUES
 (1,8,'a',to_timestamp(850),100,0),(1,8,'a',to_timestamp(890),100,0),(1,8,'a',to_timestamp(950),20,80),
 (2,8,'a',to_timestamp(955),200,0),(3,8,'x',to_timestamp(912),90,10),(3,8,'x',to_timestamp(930),10,90),
 (1,9,'a',to_timestamp(900),100,0),(1,9,'a',to_timestamp(910),0,100),(1,8,'a',to_timestamp(965),10,90);`)
	require.NoError(t, err)
	b := QualityBridge{db: db}
	target := q.MonitorTarget{Target: q.Target{Point: q.Point{Group: 8}}, Members: []q.MonitorMember{{ID: 1}, {ID: 2}}}
	_, err = db.Exec(`UPDATE usage_logs SET first_token_ms=1000 WHERE account_id=2`)
	require.NoError(t, err)
	targets := map[string]q.MonitorTarget{"a": target, "b": {Members: []q.MonitorMember{{ID: 3}}}}
	job := q.TrafficRequest{Source: "a", From: 840, Through: 1080, Step: 120}
	other := job
	other.Source = "b"
	readings, err := b.readTraffic(context.Background(), 8, []q.TrafficRequest{job, other}, targets)
	require.NoError(t, err)
	require.Equal(t, q.MonitorCache{Rate: 20, Peak: 100.0 * 80 / 300, Samples: 3, Minutes: 2, FirstMS: 325, BestFirstMS: 100, FirstSamples: 4, FirstMinutes: 2}, readings[0].Rounds[0])
	require.Equal(t, 90., readings[0].Rounds[1].Rate)
	require.Equal(t, 90., readings[1].Rounds[0].Rate)
	require.Zero(t, readings[1].Rounds[1])
	job.Since = 951
	readings, err = b.readTraffic(context.Background(), 8, []q.TrafficRequest{job}, targets)
	require.NoError(t, err)
	require.Equal(t, q.MonitorCache{Samples: 1, Minutes: 1, FirstMS: 1000, BestFirstMS: 1000, FirstSamples: 1, FirstMinutes: 1}, readings[0].Rounds[0])

	// Unequal input lengths: 80 + 0 + 90 cache hits across 100 + 200 + 300 tokens, including the switch to account 2.
	_, err = db.Exec(`UPDATE usage_logs SET input_tokens=210 WHERE account_id=1 AND created_at=to_timestamp(965)`)
	require.NoError(t, err)
	job.Since, job.WindowFrom, job.WindowThrough = 0, 900, 1020
	other.WindowFrom, other.WindowThrough = 960, 1020
	other.Through = other.From
	readings, err = b.readTraffic(t.Context(), 8, []q.TrafficRequest{job, other}, targets)
	require.NoError(t, err)
	require.Equal(t, 20., readings[0].Rounds[0].Rate)
	require.Equal(t, 30., readings[0].Rounds[1].Rate)
	require.Equal(t, &q.MonitorCache{Samples: 3, Rate: 100.0 * 170 / 600}, readings[0].Window)
	require.Equal(t, int64(600), readings[0].WindowTokens)
	require.Equal(t, int64(170), readings[0].WindowHits)
	require.Empty(t, readings[1].Rounds)
	require.Equal(t, &q.MonitorCache{}, readings[1].Window)
	job.Through = job.From
	job.WindowFrom, job.WindowThrough = 951, 1020
	readings, err = b.readTraffic(t.Context(), 8, []q.TrafficRequest{job}, targets)
	require.NoError(t, err)
	require.Equal(t, &q.MonitorCache{Samples: 2, Rate: 18}, readings[0].Window)
	t.Run("previous account not in current batch", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens,api_key_id,model,inbound_endpoint) VALUES
		(3,8,'a',to_timestamp(978),90,10,2,'m','/v1/responses'),
		(3,8,'a',to_timestamp(979),100,0,3,'m','/v1/responses'),
		(3,8,'a',to_timestamp(980),100,0,2,'other','/v1/responses'),
		(3,8,'a',to_timestamp(981),100,0,2,'m','/v1/chat/completions'),
		(3,9,'a',to_timestamp(982),100,0,2,'m','/v1/responses'),
		(3,8,'a',to_timestamp(2900),100,0,2,'m','/v1/responses')`)
		require.NoError(t, err)
		other.WindowThrough = 3000
		readings, err := b.readTraffic(t.Context(), 8, []q.TrafficRequest{other}, targets)
		require.NoError(t, err)
		require.Equal(t, &q.MonitorCache{Samples: 1, Rate: 10}, readings[0].Window)
	})
	t.Run("actual income and account costs", func(t *testing.T) {
		_, err := db.Exec(`CREATE TEMP TABLE account_groups(group_id bigint, account_id bigint, created_at timestamptz);
        INSERT INTO account_groups VALUES (8,1),(8,2),(8,3),(8,4),(8,5),(9,1),(10,2);
        ALTER TABLE usage_logs ADD COLUMN actual_cost numeric(20,10), ADD COLUMN account_stats_cost numeric(20,10),
            ADD COLUMN total_cost numeric(20,10), ADD COLUMN account_rate_multiplier numeric(10,4);
        INSERT INTO usage_logs(group_id, account_id, created_at, actual_cost, account_stats_cost, total_cost, account_rate_multiplier) VALUES
        (8,1,to_timestamp(3600),1,4,100,1.5),
        (8,1,to_timestamp(3800),4,null,1,null),
        (8,1,to_timestamp(3599),100,null,0,null),
        (8,1,to_timestamp(7200),100,null,0,null),
        (8,2,to_timestamp(4000),0,null,1,null),
        (8,2,to_timestamp(4500),10,null,1,null),
        (8,3,to_timestamp(5000),0,null,3,null),
        (8,4,to_timestamp(5000),0.3,0.1,100,3),
        (8,5,to_timestamp(5000),0.3,null,0.3000000001,null),
        (8,6,to_timestamp(5000),0,null,20,null),
        (9,1,to_timestamp(5000),100,null,1,null),
        (9,1,to_timestamp(7199),2,null,3,null);`)
		require.NoError(t, err)
		requests := []q.LossRequest{
			{Group: 8, Through: 7200, Policy: q.LossPolicy{Minutes: 60, Interval: 5}},
			{Group: 9, Through: 7200, Policy: q.LossPolicy{Minutes: 1, Interval: 5}},
			{Group: 10, Through: 7200, Policy: q.LossPolicy{Minutes: 60, Interval: 5}},
		}
		reports, err := b.readLosses(t.Context(), requests)
		require.NoError(t, err)
		require.Equal(t, []q.AccountLoss{
			{Account: 3, Requests: 1, Revenue: 0, Cost: 3, Difference: 3},
			{Account: 1, Requests: 2, Revenue: 5, Cost: 7, Difference: 2},
			{Account: 5, Requests: 1, Revenue: 0.3, Cost: 0.3000000001, Difference: 0.0000000001},
		}, reports[0].Accounts)
		require.Equal(t, []q.AccountLoss{{Account: 1, Requests: 1, Revenue: 2, Cost: 3, Difference: 1}}, reports[1].Accounts)
		require.Empty(t, reports[2].Accounts)

		// Exercise the same internal requests and admin state used by the running bridge.
		b.token = strings.Repeat("t", 32)
		server, err := q.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"), b.token, "")
		require.NoError(t, err)
		defer server.Close()
		api := httptest.NewServer(server)
		defer api.Close()
		b.url = api.URL
		admin := func(method, path, body string, out any) {
			t.Helper()
			res, err := b.Do(t.Context(), method, q.Prefix+path, strings.NewReader(body))
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, 200, res.StatusCode)
			require.NoError(t, json.NewDecoder(res.Body).Decode(&struct{ Data any }{out}))
		}
		var config q.Config
		admin("PUT", "monitor", `{"Group":8,"Plan":{"Group":8,"Enabled":true,"Minutes":10,"Model":"m","Protocol":"responses"}}`, &config)
		target := q.MonitorTarget{Plan: config.Monitors[0], Target: q.Target{Point: q.Point{Group: 8, Account: 1}}, Members: []q.MonitorMember{{ID: 1}, {ID: 2}}}
		batch := q.MonitorBatch{CheckLosses: true, Revision: config.Revision, Targets: map[string]q.MonitorTarget{"a": target}}
		var update q.MonitorUpdate
		require.NoError(t, b.call(t.Context(), "monitors", batch, &update))
		require.Len(t, update.Losses, 1)
		_, err = db.Exec(`INSERT INTO usage_logs(group_id, account_id, created_at, actual_cost, total_cost) VALUES (8,1,to_timestamp($1),2,3),(8,2,to_timestamp($1),10,1)`, update.Losses[0].Through-30)
		require.NoError(t, err)
		b.collectLosses(t.Context(), update.Losses)
		var state struct{ Losses map[int64]q.LossReport }
		admin("GET", "state", "", &state)
		require.Equal(t, []q.AccountLoss{{Account: 1, Requests: 1, Revenue: 2, Cost: 3, Difference: 1}}, state.Losses[8].Accounts)
	})
}

func TestQualityMonitorCacheTrialRouting(t *testing.T) {
	ctx := t.Context()
	s := openAIResetTestScheduler(0)
	g := s.service
	group, child := int64(8), int64(9)
	a := Account{ID: 1, GroupIDs: []int64{group, child}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1, Priority: 100}
	b := a
	b.ID, b.Priority = 2, 1
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a, b}}
	cache := &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
	g.cache = cache
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}, child: {1: q.MonitorLow}}, map[int64]int64{child: group})
	require.Equal(t, q.MonitorTrial, g.groupActions(&child)[1])
	var sampled, regular string
	count := 0
	for i := range 10000 {
		key := strconv.Itoa(i)
		r := routing(g.withMonitorRouting(ctx, &group, key))
		if r.stopped(1) {
			regular = key
		} else {
			sampled = key
			count++
		}
	}
	require.InDelta(t, 500, count, 80)
	choose := func(key string, want int64) {
		t.Helper()
		got, err := g.SelectAccountForModel(ctx, &group, key, "gpt-5.1")
		require.NoError(t, err)
		require.Equal(t, want, got.ID)
	}
	choose("", 2)
	require.NoError(t, g.setStickySessionAccountID(ctx, &group, regular, 1, openaiStickySessionTTL))
	choose(regular, 2)
	choose(sampled, 1)
	require.NoError(t, g.setStickySessionAccountID(ctx, &group, sampled, 1, openaiStickySessionTTL))
	choose(sampled, 1)
	require.NoError(t, g.setStickySessionAccountID(ctx, &group, sampled, 2, openaiStickySessionTTL))
	choose(sampled, 2)
	advanced := OpenAIAccountScheduleRequest{GroupID: &group}
	_, reason := s.isAccountRequestCompatibleReason(g.withMonitorRouting(ctx, &group, regular), &a, advanced)
	require.Equal(t, "runtime_blocked", reason)
	plan := openAIAccountLoadPlan{recovery: routing(g.withMonitorRouting(ctx, &group, sampled)), topK: 1, candidates: []openAIAccountCandidateScore{{account: &a, score: 1}, {account: &b, score: 99}}}
	require.Equal(t, a.ID, s.buildOpenAISelectionOrder(advanced, plan)[0].account.ID)
	advanced.StickyWeighted, advanced.StickyAccountID = true, b.ID
	require.Equal(t, b.ID, s.buildOpenAISelectionOrder(advanced, plan)[0].account.ID)
	r := errorRouting{rank: map[int64]int{1: 101}}
	r.applyCacheTrial(g.groupActions(&group), sampled)
	require.True(t, r.stopped(1))
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}, child: {1: q.MonitorStop}}, map[int64]int64{child: group})
	require.True(t, g.monitorStopped(&child, 1))
}
