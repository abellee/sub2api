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
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/scheduling"
	"github.com/stretchr/testify/require"
)

func (g *OpenAIGatewayService) installMonitorActions(actions q.MonitorActions, sources map[int64]int64, trials q.TrialGroups, ratings ...q.MonitorRatings) *monitorSnapshot {
	u := q.MonitorUpdate{Actions: actions, Trials: trials}
	if len(ratings) > 0 {
		u.Ratings = ratings[0]
	}
	s := newMonitorSnapshot(u, sources)
	g.monitors.Store(s)
	return s
}

func TestQualityMonitorOAuth(t *testing.T) {
	a := &Account{ID: 2, GroupIDs: []int64{8}, Schedulable: true, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Credentials: map[string]any{"access_token": "test-private"}}
	p := q.MonitorPlan{Enabled: true, Group: 8, Model: "gpt-5", Protocol: "chat"}
	targets, reps := monitorTargets(nil, "local", []q.MonitorPlan{p}, []*Account{a})
	target := targets["8/unsupported-2"]
	require.True(t, target.OAuth && target.Available)
	require.Equal(t, "responses", target.Protocol)
	require.Empty(t, target.Issue)
	require.Len(t, reps, 1)
	raw, err := json.Marshal(targets)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "test-private")
	upstream := &ipv6HTTPStub{}
	bridge := &QualityBridge{gateway: &OpenAIGatewayService{httpUpstream: upstream}}
	in, issue := bridge.monitorProbeInput(t.Context(), target, a, "job")
	require.Empty(t, issue)
	require.Empty(t, in.Key)
	require.NotNil(t, in.Responses)
	resp, err := in.Responses(t.Context(), map[string]any{"model": target.Upstream, "input": []any{map[string]any{"role": "user", "content": "hello"}}, "stream": true}, "probe")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, 1, upstream.calls)
}

func TestQualityMonitorOAuthFirst(t *testing.T) {
	ctx := t.Context()
	group, other := int64(8), int64(9)
	key := Account{ID: 1, GroupIDs: []int64{group, other}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1, Priority: 1}
	oauth := key
	oauth.ID, oauth.Type, oauth.Priority = 2, AccountTypeOAuth, 100
	s := openAIResetTestScheduler(0)
	g := s.service
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{key, oauth}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
	set := func(actions q.MonitorActions) {
		g.monitors.Store(newMonitorSnapshot(q.MonitorUpdate{OAuthFirst: map[int64]bool{group: true}, Actions: actions}, nil))
	}
	choose := func(id int64, session string, excluded map[int64]struct{}, want int64) {
		t.Helper()
		got, err := g.SelectAccountForModelWithExclusions(ctx, &id, session, "gpt-5.1", excluded)
		require.NoError(t, err)
		require.Equal(t, want, got.ID)
	}
	choose(group, "bound", nil, key.ID)
	set(nil)
	choose(group, "bound", nil, key.ID)
	choose(group, "", nil, oauth.ID)
	choose(other, "", nil, key.ID)
	choose(group, "", map[int64]struct{}{oauth.ID: {}}, key.ID)
	for _, action := range []string{q.MonitorStop, q.MonitorLow, q.MonitorTrial} {
		set(q.MonitorActions{group: {oauth.ID: action}})
		choose(group, "", nil, key.ID)
	}
	set(nil)
	r := routing(g.withMonitorRouting(ctx, &group, ""))
	req := OpenAIAccountScheduleRequest{GroupID: &group}
	plan := openAIAccountLoadPlan{recovery: r, topK: 1, candidates: []openAIAccountCandidateScore{{account: &key, score: 99}, {account: &oauth, score: 1}}}
	order := s.buildOpenAISelectionOrder(req, plan)
	require.Len(t, order, 2)
	require.Same(t, &oauth, order[0].account)
	require.Same(t, &key, order[1].account)
	req.StickyWeighted, req.StickyAccountID = true, key.ID
	require.Same(t, &key, s.buildOpenAISelectionOrder(req, plan)[0].account)
	req.StickyAccountID = 77
	require.Same(t, &oauth, s.buildOpenAISelectionOrder(req, plan)[0].account)
	plan.recovery.rank = map[int64]int{oauth.ID: 5}
	require.Same(t, &key, s.buildOpenAISelectionOrder(req, plan)[0].account)
	plan.recovery = r
	plan.recovery.preferCacheTrial = true
	set(q.MonitorActions{group: {key.ID: q.MonitorTrial}})
	require.Same(t, &key, s.buildOpenAISelectionOrder(OpenAIAccountScheduleRequest{GroupID: &group}, plan)[0].account)
}

func TestQualityMonitorOAuthFirstCapacity(t *testing.T) {
	group := int64(8)
	key := Account{ID: 1, GroupIDs: []int64{group}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1, Priority: 1}
	first, second := key, key
	first.ID, first.Type, first.Priority = 2, AccountTypeOAuth, 20
	second.ID, second.Type, second.Priority = 3, AccountTypeOAuth, 50
	for _, mode := range []string{"advanced", "legacy", "legacy without batch"} {
		t.Run(mode, func(t *testing.T) {
			s := openAIResetTestScheduler(0)
			g := s.service
			g.cfg = newSchedulerTestSubscriptionPriorityConfig()
			g.cfg.Gateway.Scheduling.LoadBatchEnabled = mode == "legacy"
			g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{key, first, second}}
			g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
			g.monitors.Store(newMonitorSnapshot(q.MonitorUpdate{OAuthFirst: map[int64]bool{group: true}}, nil))
			var attempts []int64
			slots := map[int64]bool{first.ID: false, second.ID: true, key.ID: true}
			g.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{acquireResults: slots, acquiredIDs: &attempts})
			choose := func(want int64, order []int64) {
				t.Helper()
				attempts = nil
				ctx := t.Context()
				var result *AccountSelectionResult
				var err error
				if mode == "advanced" {
					req := OpenAIAccountScheduleRequest{GroupID: &group, Platform: PlatformOpenAI, RequestedModel: "gpt-5.1", RequiredTransport: OpenAIUpstreamTransportAny, SubscriptionPriority: true}
					result, _, _, _, err = s.selectByLoadBalance(g.withMonitorRouting(ctx, &group, ""), req)
				} else {
					result, err = g.SelectAccountWithLoadAwareness(ctx, &group, "", "gpt-5.1", nil)
				}
				require.NoError(t, err)
				require.True(t, result.Acquired)
				result.ReleaseFunc()
				require.Equal(t, want, result.Account.ID)
				require.Equal(t, order, attempts)
			}
			choose(second.ID, []int64{first.ID, second.ID})
			slots[second.ID] = false
			choose(key.ID, []int64{first.ID, second.ID, key.ID})
		})
	}
}

func TestQualityMonitorDeduplicatesGroup(t *testing.T) {
	p := q.MonitorPlan{Group: 8, Enabled: true, Model: "gpt-5", Protocol: "responses", Minutes: 10, CacheMin: 70}
	makeAccount := func(id int64, base, key string) *Account {
		return &Account{ID: id, Schedulable: true, GroupIDs: []int64{8, 9}, Status: StatusActive, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Credentials: map[string]any{"base_url": base, "api_key": key}}
	}
	a := makeAccount(1, "https://Provider.invalid:443/v1/", "test-private")
	b := makeAccount(2, "https://provider.invalid", "test-private")
	a.Schedulable = false
	c := makeAccount(3, "https://provider.invalid", "other")
	d := makeAccount(4, "https://provider.invalid/Path", "other")
	unbound := makeAccount(5, "https://provider.invalid", "test-private")
	unbound.GroupIDs = []int64{9}
	e := makeAccount(6, "https://provider.invalid", "test-private")
	e.Type = AccountTypeOAuth
	clone := makeAccount(7, "https://Provider.invalid:443/v1/", "test-private")
	off := makeAccount(8, "https://other.invalid", "off")
	off.Schedulable = false
	targets, pool := monitorTargets(nil, "local", []q.MonitorPlan{p}, []*Account{b, c, d, a, unbound, e, clone, off})
	require.Len(t, targets, 4)
	require.Len(t, pool, 3)
	for k, target := range targets {
		if target.Account == 2 {
			require.Same(t, b, pool[k])
			require.True(t, target.Available)
			require.Len(t, target.Members, 2)
			require.Equal(t, int64(7), target.Members[1].ID)
		}
		for _, m := range target.Members {
			require.NotContains(t, []int64{1, 8}, m.ID)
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
	g.installMonitorActions((q.MonitorActions{one: {1: q.MonitorStop}}), nil, nil)
	require.True(t, g.monitorStopped(&one, 1))
	require.False(t, g.monitorStopped(&two, 1))
	require.False(t, g.monitorStopped(nil, 1))
	_, reason := s.isAccountRequestCompatibleReason(context.Background(), a, OpenAIAccountScheduleRequest{GroupID: &one})
	require.Equal(t, "runtime_blocked", reason)
	g.installMonitorActions((q.MonitorActions{one: {1: q.MonitorLow}}), nil, nil)
	req := OpenAIAccountScheduleRequest{GroupID: &one, StickyWeighted: true, StickyAccountID: 1}
	plan := openAIAccountLoadPlan{topK: 1, candidates: []openAIAccountCandidateScore{{account: a, score: 99}, {account: b, score: 1}}}
	order := s.buildOpenAISelectionOrder(req, plan)
	require.Len(t, order, 2)
	require.Same(t, b, order[0].account)
	require.Same(t, a, order[1].account)
	req.GroupID = &two
	require.Same(t, a, s.buildOpenAISelectionOrder(req, plan)[0].account)
	legacy := []*Account{a, b}
	monitorOrder(g.groupActions(&one), legacy, func(a *Account) *Account { return a }, errorRouting{})
	require.Same(t, b, legacy[0])
	a.Priority = 4
	a.Schedulable = false
	g.installMonitorActions((nil), nil, nil)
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
	g.installMonitorActions((q.MonitorActions{one: {1: q.MonitorStop}, two: {1: q.MonitorLow}, 10: {1: q.MonitorStop}}), nil, nil)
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
	g.installMonitorActions((nil), nil, nil)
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
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "312_usage_quality_session_hash.sql"))
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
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

	// Unequal input lengths: 80 + 0 + 90 cache hits across 100 + 200 + 300 tokens, including a switch between clones of the same source.
	_, err = db.Exec(`UPDATE usage_logs SET input_tokens=210 WHERE account_id=1 AND created_at=to_timestamp(965)`)
	require.NoError(t, err)
	job.Since, job.WindowFrom, job.WindowThrough = 0, 900, 1020
	other.WindowFrom, other.WindowThrough = 960, 1020
	other.Through = other.From
	readings, err = b.readTraffic(t.Context(), 8, []q.TrafficRequest{job, other}, targets)
	require.NoError(t, err)
	require.Equal(t, 20., readings[0].Rounds[0].Rate)
	require.Equal(t, 30., readings[0].Rounds[1].Rate)
	require.Equal(t, &q.MonitorCache{Samples: 3, Rate: 100.0 * 170 / 600, FirstSamples: 3, FirstMS: 400}, readings[0].Window)
	require.Equal(t, int64(600), readings[0].WindowTokens)
	require.Equal(t, int64(170), readings[0].WindowHits)
	require.Equal(t, int64(430), readings[0].LargestMiss)
	require.Empty(t, readings[1].Rounds)
	require.Equal(t, &q.MonitorCache{}, readings[1].Window)
	job.Through = job.From
	job.WindowFrom, job.WindowThrough = 951, 1020
	readings, err = b.readTraffic(t.Context(), 8, []q.TrafficRequest{job}, targets)
	require.NoError(t, err)
	require.Equal(t, &q.MonitorCache{Samples: 2, Rate: 18, FirstSamples: 2, FirstMS: 550}, readings[0].Window)
	t.Run("group window uses actual tokens and requests across independent trial cursors", func(t *testing.T) {
		pool := map[string]q.MonitorTarget{"a": target, "b": {Target: q.Target{Point: q.Point{Group: 8}}, Members: []q.MonitorMember{{ID: 3}}}}
		req := q.TrafficRequest{Source: "a", Step: 60, From: 960, Through: 960, WindowFrom: 951, WindowThrough: 1020, GroupFrom: 900, GroupThrough: 1020}
		got, err := b.readTraffic(t.Context(), 8, []q.TrafficRequest{req}, pool)
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, 2, got[0].Window.Samples)
		g := got[0].GroupTraffic
		require.NotNil(t, g)
		require.Equal(t, 4, g.Samples)
		require.InDelta(t, 100.*260/700, g.Rate, 1e-9)
		require.Equal(t, 5, g.FirstSamples)
		require.Equal(t, 280., g.FirstMS)
		require.Equal(t, 400., g.SourceFirstMS)
		require.Equal(t, 1000., g.AccountFirstMS[2])
		require.InDelta(t, 100.*170/600, g.SourceRate, 1e-9)
	})
	t.Run("largest session aggregates all of its turns across clones", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens) VALUES
			(1,28,'a',to_timestamp(900),10,0),(2,28,'a',to_timestamp(910),140,110),(1,28,'a',to_timestamp(920),180,20),
			(1,28,'b',to_timestamp(905),30,0),(2,28,'b',to_timestamp(915),190,810)`)
		require.NoError(t, err)
		req := q.TrafficRequest{Source: "a", From: 900, Through: 900, WindowFrom: 900, WindowThrough: 960, Step: 60}
		got, err := b.readTraffic(t.Context(), 28, []q.TrafficRequest{req}, targets)
		require.NoError(t, err)
		require.Equal(t, 3, got[0].Window.Samples)
		require.Equal(t, int64(1450), got[0].WindowTokens)
		require.Equal(t, int64(940), got[0].WindowHits)
		require.Equal(t, int64(320), got[0].LargestMiss)
		require.Equal(t, int64(450), got[0].LargestTokens)
		require.Equal(t, 2, got[0].LargestSamples)
	})
	t.Run("per-account first tokens use the latest valid requests in order", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,created_at,first_token_ms)
    SELECT 1,19,to_timestamp(1200),n FROM generate_series(1,24) n;
    INSERT INTO usage_logs(account_id,group_id,created_at,first_token_ms,output_tokens) VALUES
    (1,19,to_timestamp(1210),0,1),(1,19,to_timestamp(1220),30000,0),(1,19,to_timestamp(1260),20000,1),
    (2,19,to_timestamp(1205),36000,1),(2,19,to_timestamp(1215),26000,1),(2,20,to_timestamp(1215),37000,1)`)
		require.NoError(t, err)
		req := q.TrafficRequest{Source: "a", From: 1200, Through: 1200, Step: 120, AccountFrom: 1200, AccountThrough: 1260, TrialSince: map[int64]int64{2: 1210}}
		readings, err := b.readTraffic(t.Context(), 19, []q.TrafficRequest{req}, targets)
		require.NoError(t, err)
		require.Empty(t, readings[0].Rounds)
		require.Len(t, readings[0].AccountMS[1], 20)
		require.Equal(t, int64(5), readings[0].AccountMS[1][0])
		require.Equal(t, int64(24), readings[0].AccountMS[1][19])
		require.Equal(t, []int64{26000}, readings[0].AccountMS[2])
	})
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
		require.Zero(t, readings[0].Window.Samples)
		require.Equal(t, 1, readings[0].Switched)
	})
	t.Run("same-source turns after a transfer and routing fallback", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,quality_session_hash,created_at,input_tokens,cache_read_tokens) VALUES
        (1,18,NULL,'key',to_timestamp(5800),20,80),
        (3,18,NULL,'key',to_timestamp(5810),100,0),
        (3,18,NULL,'key',to_timestamp(5820),5,95),
        (3,18,'key',NULL,to_timestamp(5830),100,0),
        (3,18,NULL,NULL,to_timestamp(5840),100,0),
        (3,18,NULL,NULL,to_timestamp(5850),100,0),
        (1,18,NULL,'key',to_timestamp(5860),100,0),
        (3,18,NULL,'key',to_timestamp(5870),100,0)`)
		require.NoError(t, err)
		req := q.TrafficRequest{Source: "b", From: 5800, Through: 5920, Step: 120, WindowFrom: 5800, WindowThrough: 5920}
		readings, err := b.readTraffic(t.Context(), 18, []q.TrafficRequest{req}, targets)
		require.NoError(t, err)
		got := readings[0]
		require.Equal(t, 2, got.Switched)
		require.Equal(t, 2, got.Unidentified)
		require.Equal(t, 1, got.Window.Samples)
		require.Equal(t, 95., got.Window.Rate)
		require.Equal(t, 95., got.Rounds[0].Rate)
		require.Equal(t, 6, got.Rounds[0].FirstSamples)
	})
	t.Run("ten transfers cannot stop twenty good followups", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens)
        SELECT CASE WHEN turn=0 THEN 1 ELSE 3 END,27,'session-'||n,to_timestamp(10000+n*10+turn),
        CASE WHEN turn<=1 THEN 64 ELSE 6 END,CASE WHEN turn<=1 THEN 36 ELSE 94 END
        FROM generate_series(1,10) n CROSS JOIN generate_series(0,3) turn`)
		require.NoError(t, err)
		requests := []q.TrafficRequest{
			{Source: "a", From: 10000, Through: 10120, Step: 120, WindowFrom: 10000, WindowThrough: 10120},
			{Source: "b", From: 10000, Through: 10120, Step: 120, WindowFrom: 10000, WindowThrough: 10120},
		}
		readings, err := b.readTraffic(t.Context(), 27, requests, targets)
		require.NoError(t, err)
		r := readings[1]
		require.Equal(t, 10, r.Switched)
		require.Equal(t, 20, r.Window.Samples)
		require.Equal(t, 94., r.Window.Rate)
		require.Equal(t, 94., r.Rounds[0].Rate)
		require.Equal(t, 30, r.Rounds[0].FirstSamples)
	})
	t.Run("history refresh uses the same source rule", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens) VALUES
        (1,8,'a',now()-interval '2 hours',100,0),(2,8,'a',now()-interval '119 minutes',4,96),
        (3,8,'a',now()-interval '118 minutes',100,0),(3,8,'a',now()-interval '117 minutes',9,91),
        (1,8,'a',now()-interval '27 hours',100,0),(1,8,'a',now()-interval '26 hours 59 minutes',100,0)`)
		require.NoError(t, err)
		for key, target := range targets {
			target.Group = 8
			target.Plan.CacheMin = 70
			targets[key] = target
		}
		b.attachMonitorHistory(t.Context(), targets)
		b.wg.Wait()
		b.attachMonitorHistory(t.Context(), targets)
		require.Equal(t, 1, targets["a"].History.Samples)
		require.Equal(t, 96., targets["a"].History.Rate)
		require.Equal(t, 91., targets["b"].History.Rate)
		require.InDelta(t, time.Now().Unix(), targets["b"].History.Through, 60)
	})
	t.Run("group ratings include retries once and ignore client errors", func(t *testing.T) {
		_, err := db.Exec(`CREATE TEMP TABLE ops_error_logs(id serial,group_id bigint default 8,account_id bigint,model text default 'm',created_at timestamptz default to_timestamp(980),inbound_endpoint text default '/v1/responses',error_phase text default 'upstream',error_owner text default 'provider',status_code int,upstream_status_code int,upstream_errors jsonb,is_business_limited boolean);
  INSERT INTO ops_error_logs(account_id,status_code,upstream_status_code,upstream_errors) VALUES
  (2,200,502,'[{"failover_result":{"attempts":[{"account_id":1,"status_code":502,"result":"failed"},{"account_id":1,"status_code":502,"result":"failed"},{"account_id":2,"result":"success"}]}}]'),
  (2,429,429,null),(2,409,409,null),(2,499,502,null),
  (3,200,503,'[{"account_id":1,"upstream_status_code":503}]');
  INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens,model) VALUES
  (1,8,'s',to_timestamp(970),100,0,'test-model'),(2,8,'s',to_timestamp(980),5,95,'test-model'),
  (3,8,'s',to_timestamp(990),100,0,'test-model');`)
		require.NoError(t, err)
		p, err := b.readPreferences(t.Context(), targets, 1020)
		require.NoError(t, err)
		require.Equal(t, 2, p.groups[8][1]["m"].Failures)
		require.Equal(t, 1, p.groups[8][2]["m"].Failures)
		require.Zero(t, p.groups[8][3]["m"].Failures)
		require.Equal(t, 1, p.groups[8][2]["test-model"].Outputs)
		require.Equal(t, p.groups[8][2]["test-model"].Score, p.groups[8][3]["test-model"].Score, "one followup cannot bias cache selection")
		_, err = db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens,model)
		SELECT CASE WHEN n%2=0 THEN 1 ELSE 2 END,8,'clones',to_timestamp(900+n),
		CASE WHEN n%2=0 THEN 2 ELSE 10 END,CASE WHEN n%2=0 THEN 98 ELSE 190 END,'new-model'
		FROM generate_series(0,20) n`)
		require.NoError(t, err)
		p, err = b.readPreferences(t.Context(), targets, 1020)
		require.NoError(t, err)
		require.InDelta(t, .96, p.cacheRates[scheduling.Key{Group: 8, Account: 1, Model: "new-model"}], 1e-9)
		require.Equal(t, int64(1), p.groups[8][2]["new-model"].SourceID)
		require.Zero(t, p.groups[8][2]["test-model"].SourceID)
		require.Empty(t, p.groups[9])
	})
	t.Run("each monitored group scores shared accounts using its own samples", func(t *testing.T) {
		t.Setenv("SCHEDULERD_MODE_FILE", "")
		t.Setenv("SCHEDULERD_MODE", "off")
		plans := []q.MonitorPlan{
			{Group: 41, Enabled: true, Model: "m", CacheMin: 80},
			{Group: 42, Enabled: true, Model: "m"},
			{Group: 43, Enabled: true, Model: "m", TimedCache: q.TimedCachePolicy{MinSamples: 21}},
			{Group: 44, Enabled: false, Model: "m"},
		}
		a := Account{ID: 1, GroupIDs: []int64{41, 42, 43, 44}, Status: StatusActive, Platform: PlatformOpenAI,
			Type: AccountTypeAPIKey, Schedulable: true, Credentials: map[string]any{"base_url": "https://provider.invalid", "api_key": "test"}}
		clone := a
		clone.ID = 2
		pool, _ := monitorTargets(nil, "local", plans, []*Account{&a, &clone})
		require.Len(t, pool, 3)
		_, err := db.Exec(`INSERT INTO usage_logs(account_id,group_id,session_id,created_at,input_tokens,cache_read_tokens,model)
			SELECT 1+n%2,g,'shared',to_timestamp(20000+n),100-hit,hit,model
			FROM (VALUES (41,'m',65),(42,'m',97),(42,'other',74),(43,'m',99),(44,'m',100)) v(g,model,hit)
			CROSS JOIN generate_series(0,20) n`)
		require.NoError(t, err)
		p, err := b.readPreferences(t.Context(), pool, 20100)
		require.NoError(t, err)
		require.Equal(t, map[scheduling.Key]float64{
			{Group: 41, Account: 1, Model: "m"}:     .65,
			{Group: 42, Account: 1, Model: "m"}:     .97,
			{Group: 42, Account: 1, Model: "other"}: .74,
		}, p.cacheRates)
		for _, id := range []int64{1, 2} {
			require.Equal(t, int64(1), p.groups[42][id]["m"].SourceID)
			require.Zero(t, p.groups[43][id]["m"].SourceID)
			require.Less(t, p.groups[41][id]["m"].Score, p.groups[43][id]["m"].Score)
			require.Less(t, p.groups[43][id]["m"].Score, p.groups[42][id]["m"].Score)
		}
		require.NotContains(t, p.groups, int64(44))
	})
	t.Run("actual income and account costs", func(t *testing.T) {
		_, err := db.Exec(`CREATE TEMP TABLE accounts(id bigint, schedulable boolean, status text default 'active',deleted_at timestamptz);
        INSERT INTO accounts(id,schedulable) SELECT id,id<>6 FROM generate_series(1,6) id;
        CREATE TEMP TABLE account_groups(group_id bigint, account_id bigint, created_at timestamptz);
        INSERT INTO account_groups VALUES (8,1),(8,2),(8,3),(8,4),(8,5),(8,6),(9,1),(10,2);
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
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}, child: {1: q.MonitorLow}}, map[int64]int64{child: group}, nil)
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
	r.applyCacheTrial(g.groupActions(&group), sampled, nil)
	require.True(t, r.stopped(1))
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}, child: {2: q.MonitorTrial}}, map[int64]int64{child: group},
		q.TrialGroups{group: {{Accounts: []int64{1}, Weight: 1}}, child: {{Accounts: []int64{2}, Weight: 1}}})
	require.Equal(t, []int64{2}, routing(g.withMonitorRouting(ctx, &child, sampled)).trialAccounts)
	require.Equal(t, []int64{1}, routing(g.withMonitorRouting(ctx, &group, sampled)).trialAccounts)
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}, child: {1: q.MonitorStop}}, map[int64]int64{child: group}, nil)
	require.True(t, g.monitorStopped(&child, 1))
}

func TestQualityMonitorTrialFallbackIsolation(t *testing.T) {
	ctx := t.Context()
	g := openAIResetTestScheduler(0).service
	group, child := int64(8), int64(9)
	a := Account{ID: 1, GroupIDs: []int64{group, child}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1}
	b := a
	b.ID = 2
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a, b}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial, 2: q.MonitorLow}}, map[int64]int64{child: group}, nil)
	regular := "regular"
	for routing(g.withMonitorRouting(ctx, &child, regular)).preferCacheTrial {
		regular += "x"
	}
	excluded := map[int64]struct{}{2: {}}
	got, err := g.SelectAccountForModelWithExclusions(ctx, &child, regular, "gpt-5", excluded)
	require.NoError(t, err)
	require.Equal(t, a.ID, got.ID)
	// The fallback binding must not keep a regular session on the trial.
	got, err = g.SelectAccountForModel(ctx, &child, regular, "gpt-5")
	require.NoError(t, err)
	require.Equal(t, b.ID, got.ID)
	selection, err := g.SelectAccountWithLoadAwareness(ctx, &child, regular, "gpt-5", excluded)
	require.NoError(t, err)
	require.Equal(t, a.ID, selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial, 2: q.MonitorStop}}, map[int64]int64{child: group}, nil)
	got, err = g.SelectAccountForTokenCount(ctx, &child, regular, "gpt-5", "", PlatformOpenAI)
	require.NoError(t, err)
	require.Equal(t, a.ID, got.ID)
	a.Schedulable = false
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a, b}}
	_, err = g.SelectAccountForModel(ctx, &child, "", "gpt-5")
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
}

func TestQualityMonitorTrialFallbackOnlyOnExhaustion(t *testing.T) {
	g := openAIResetTestScheduler(0).service
	group := int64(8)
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}}, nil, nil)
	ctx := g.withMonitorRouting(t.Context(), &group, "")
	for _, tc := range []struct {
		err   error
		calls int
	}{{nil, 1}, {context.DeadlineExceeded, 1}, {ErrNoAvailableAccounts, 2}, {ErrNoAvailableCompactAccounts, 2}} {
		calls := 0
		_, err := selectWithTrialFallback(ctx, func(pass context.Context) (int, error) {
			calls++
			require.Equal(t, calls == 1, routing(pass).stopped(1))
			return 0, tc.err
		})
		require.Equal(t, tc.err, err)
		require.Equal(t, tc.calls, calls)
	}
}

func TestQualityMonitorTrialBySource(t *testing.T) {
	group := int64(27)
	g := openAIResetTestScheduler(0).service
	trials := q.TrialGroups{group: {{Accounts: []int64{1, 2, 3}, Weight: 1}, {Accounts: []int64{4}, Weight: 4}}}
	actions := q.MonitorActions{group: {1: q.MonitorTrial, 2: q.MonitorTrial, 3: q.MonitorTrial, 4: q.MonitorTrial}}
	g.installMonitorActions(actions, nil, trials)
	var good, total int
	for i := range 40000 {
		session := strconv.Itoa(i)
		r := routing(g.withMonitorRouting(t.Context(), &group, session))
		if !r.preferCacheTrial {
			continue
		}
		total++
		require.Equal(t, r.trialAccounts, routing(g.withMonitorRouting(t.Context(), &group, session)).trialAccounts)
		require.Equal(t, r.priority(1, q.MonitorTrial), r.priority(3, q.MonitorTrial))
		if r.priority(4, q.MonitorTrial) < r.priority(1, q.MonitorTrial) {
			good++
		}
	}
	require.InDelta(t, 2000, total, 170)
	require.InDelta(t, .8, float64(good)/float64(total), .04)
}

func TestQualityMonitorManualDisableOverridesTrial(t *testing.T) {
	group := int64(8)
	g := openAIResetTestScheduler(0).service
	a := Account{ID: 1, GroupIDs: []int64{group}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: false, Concurrency: 1}
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}}, nil, nil)
	for i := 0; i < 500; i++ {
		key := strconv.Itoa(i)
		if !routing(g.withMonitorRouting(t.Context(), &group, key)).preferCacheTrial {
			continue
		}
		require.NoError(t, g.setStickySessionAccountID(t.Context(), &group, key, 1, openaiStickySessionTTL))
		got, err := g.SelectAccountForModel(t.Context(), &group, key, "gpt-5.1")
		require.ErrorIs(t, err, ErrNoAvailableAccounts)
		require.Nil(t, got)
		return
	}
	t.Fatal("missing sampled session")
}

func TestQualityMonitorDemotedSessionRebinds(t *testing.T) {
	ctx := t.Context()
	s := openAIResetTestScheduler(0)
	g := s.service
	group := int64(8)
	a := Account{ID: 1, GroupIDs: []int64{group}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1, Priority: 1}
	b := a
	b.ID, b.Priority = 2, 100
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a, b}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorLow}}, nil, nil)
	require.NoError(t, g.setStickySessionAccountID(ctx, &group, "keep", 1, openaiStickySessionTTL))
	req := OpenAIAccountScheduleRequest{GroupID: &group, SessionHash: "keep", StickyAccountID: 1, RequestedModel: "gpt-5.1", Platform: PlatformOpenAI}
	selection, _, err := s.selectBySessionHash(ctx, req)
	require.NoError(t, err)
	require.Nil(t, selection)
	req.DisableStickyEscape = true
	selection, _, err = s.selectBySessionHash(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, selection)
	require.Equal(t, int64(1), selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
	got, err := g.SelectAccountForModel(ctx, &group, "keep", "gpt-5.1")
	require.NoError(t, err)
	require.Equal(t, int64(2), got.ID)
	id, err := g.getStickySessionAccountID(ctx, &group, "keep")
	require.NoError(t, err)
	require.Equal(t, int64(2), id)
}

func TestQualityMonitorMovableContinuation(t *testing.T) {
	s := openAIResetTestScheduler(0)
	g := s.service
	ctx := t.Context()
	group := int64(8)
	a := Account{ID: 1, GroupIDs: []int64{group}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1}
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
	g.openaiWSStateStore = NewOpenAIWSStateStore(g.cache)
	require.NoError(t, g.openaiWSStateStore.BindResponseAccount(ctx, group, "resp_first_1", 1, time.Hour))
	g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorLow}}, nil, nil)
	req := OpenAIAccountScheduleRequest{GroupID: &group, PreviousResponseID: "resp_first_1", PreviousResponseCanMove: true, RequestedModel: "gpt-5.1", Platform: PlatformOpenAI}
	selection, _, err := s.attemptPreviousResponseLayer(ctx, req, &OpenAIAccountScheduleDecision{})
	require.NoError(t, err)
	require.Nil(t, selection)
	req.PreviousResponseCanMove = false
	selection, _, err = s.attemptPreviousResponseLayer(ctx, req, &OpenAIAccountScheduleDecision{})
	require.NoError(t, err)
	require.NotNil(t, selection)
	require.Equal(t, int64(1), selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
}

func TestQualityMonitorFastTrialShare(t *testing.T) {
	actions := map[int64]string{1: q.MonitorTrial, 2: q.MonitorTrial}
	trials := []q.TrialSource{{Fast: true, Accounts: []int64{1}, Weight: 1}, {Fast: true, Accounts: []int64{2}, Weight: 1}}
	selected := 0
	for i := range 10000 {
		r := errorRouting{}
		r.applyCacheTrial(actions, strconv.Itoa(i), trials)
		if r.preferCacheTrial {
			selected++
			require.Len(t, r.trialAccounts, 1)
			require.Less(t, r.priority(r.trialAccounts[0], q.MonitorTrial), 0)
		} else {
			require.True(t, r.stopped(1) && r.stopped(2))
		}
	}
	require.InDelta(t, 1500, selected, 120)
}

func TestQualityMonitorExtraCacheShare(t *testing.T) {
	g := openAIResetTestScheduler(0).service
	parent, child := int64(27), int64(28)
	actions := q.MonitorActions{parent: {1: q.MonitorTrial, 2: q.MonitorTrial, 3: q.MonitorTrial}, child: {2: q.MonitorStop}}
	trials := q.TrialGroups{parent: {{Accounts: []int64{1, 2}, Weight: 1, ExtraPercent: 10}, {Accounts: []int64{3}, Weight: 1}}}
	g.installMonitorActions(actions, map[int64]int64{child: parent}, trials)
	var shared, extra int
	for i := range 40000 {
		session := strconv.Itoa(i)
		r := routing(g.withMonitorRouting(t.Context(), &child, session))
		if !r.preferCacheTrial {
			require.True(t, r.stopped(1) && r.stopped(3))
			continue
		}
		if !r.stopped(3) {
			shared++
			continue
		}
		extra++
		require.False(t, r.stopped(1) || r.skipSticky(1))
		require.True(t, r.skipSticky(3))
		require.True(t, g.monitorStopped(&child, 2))
		require.False(t, r.stopped(4))
		r.rank = map[int64]int{1: 101}
		require.True(t, r.stopped(1) && r.skipSticky(1))
	}
	require.InDelta(t, 2000, shared, 170)
	require.InDelta(t, 4000, extra, 230)
	r := routing(g.withMonitorRouting(t.Context(), &parent, ""))
	require.False(t, r.preferCacheTrial)
	require.True(t, r.stopped(1))
}

func TestQualityMonitorCacheOnlyKeepsOwner(t *testing.T) {
	for _, mode := range []string{"legacy", "batch", "advanced", "weighted"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			group := int64(27)
			g := openAIResetTestScheduler(0).service
			g.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService(strconv.FormatBool(mode == "advanced" || mode == "weighted"), strconv.FormatBool(mode == "weighted"))
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			g.cfg.Gateway.Scheduling.LoadBatchEnabled = mode != "legacy"
			g.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{})
			g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
			g.openaiWSStateStore = NewOpenAIWSStateStore(g.cache)
			a := Account{ID: 1, GroupIDs: []int64{group}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 10}
			b := a
			b.ID = 2
			g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a, b}}
			key := "regular"
			g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}}, nil, nil)
			for !routing(g.withMonitorRouting(ctx, &group, key)).stopped(1) {
				key += "x"
			}
			install := func(action string, cacheOnly bool) {
				u := q.MonitorUpdate{Actions: q.MonitorActions{group: {1: action}}}
				if cacheOnly {
					u.CacheOnly = map[int64]map[int64]bool{group: {1: true}}
				}
				g.monitors.Store(newMonitorSnapshot(u, nil))
			}
			pick := func(previous, session string, excluded map[int64]struct{}, want int64) {
				t.Helper()
				selection, _, err := g.SelectAccountWithScheduler(ctx, &group, previous, session, "gpt-5", excluded, OpenAIUpstreamTransportAny, false)
				require.NoError(t, err)
				require.Equal(t, want, selection.Account.ID)
				if selection.ReleaseFunc != nil {
					selection.ReleaseFunc()
				}
			}
			bind := func() { require.NoError(t, g.setStickySessionAccountID(ctx, &group, key, 1, openaiStickySessionTTL)) }
			install(q.MonitorTrial, true)
			pick("", key, nil, 2)
			bind()
			for _, action := range []string{q.MonitorLow, q.MonitorTrial, q.MonitorLow, q.MonitorTrial} {
				install(action, true)
				pick("", key, nil, 1)
				got, err := g.SelectAccountForModel(ctx, &group, key, "gpt-5")
				require.NoError(t, err)
				require.Equal(t, int64(1), got.ID)
				require.NoError(t, g.openaiWSStateStore.BindResponseAccount(ctx, group, "resp_cache_owner", 1, time.Hour))
				pick("resp_cache_owner", "", nil, 1)
			}
			pick("", key, map[int64]struct{}{1: {}}, 2)
			for _, action := range []string{q.MonitorStop, q.MonitorTrial, q.MonitorLow} {
				install(action, false)
				bind()
				pick("", key, nil, 2)
			}
		})
	}
}

func TestQualityMonitorCacheOnlyIsolation(t *testing.T) {
	g := openAIResetTestScheduler(0).service
	group, child := int64(27), int64(28)
	u := q.MonitorUpdate{
		Actions:   q.MonitorActions{group: {1: q.MonitorTrial, 2: q.MonitorTrial}, child: {2: q.MonitorLow}},
		CacheOnly: map[int64]map[int64]bool{group: {1: true, 2: true}},
	}
	g.monitors.Store(newMonitorSnapshot(u, map[int64]int64{child: group}))
	ctx := g.withMonitorRouting(t.Context(), &child, "")
	r := routing(g.withCacheBinding(ctx, &child, 1))
	require.False(t, r.stopped(1))
	require.True(t, r.stopped(2))
	require.True(t, routing(ctx).stopped(1))
	require.True(t, routing(g.withCacheBinding(ctx, &child, 2)).stopped(2))
	for _, rank := range []int{-1, 0, 90, 101} {
		r := routing(ctx)
		r.rank = map[int64]int{1: rank}
		recovery := context.WithValue(ctx, errorRoutingKey{}, r)
		require.True(t, routing(g.withCacheBinding(recovery, &child, 1)).stopped(1))
	}
}
