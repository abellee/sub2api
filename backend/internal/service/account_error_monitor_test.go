package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestGroupErrorImpactAndRecovery(t *testing.T) {
	ctx := t.Context()
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	g := openAIResetTestScheduler(0).service
	bridge := QualityBridge{gateway: g, cache: cache}
	p := q.DefaultErrorPolicy()
	p.Enabled, p.GroupMaxPercent = true, 25
	group := int64(8)
	configure := func() {
		require.NoError(t, bridge.installErrorPolicies(ctx, map[int64]errorGroup{group: {Policy: p, Members: map[int64]bool{1: true, 2: true}}}))
	}
	configure()
	finish := func(id int64, outcome string) {
		t.Helper()
		a, ok := g.BeginErrorAttempt(ctx, &group, &Account{ID: id, Concurrency: 10}, "")
		require.True(t, ok)
		require.NotNil(t, a)
		a.finish(outcome)
		a.finish(outcome)
	}
	type stats struct{ Stage, GroupTotal, GroupFailed, Wins int }
	read := func() stats {
		t.Helper()
		raw, err := bridge.ErrorStats(ctx, group, 0)
		require.NoError(t, err)
		var state stats
		require.NoError(t, json.Unmarshal(raw[1], &state))
		return state
	}
	for range 9 {
		finish(2, "ok")
	}
	finish(1, "")
	for range 3 {
		finish(1, "上游 HTTP 503")
	}
	require.Equal(t, stats{GroupTotal: 12, GroupFailed: 3}, read(), "a streak exactly at the group limit is tolerated")
	finish(1, "上游 HTTP 503")
	require.Equal(t, stats{Stage: -1, GroupTotal: 13, GroupFailed: 4}, read())
	for range 10 {
		finish(2, "ok")
	}
	require.NoError(t, cache.HSet(ctx, routeKey(group)+":1", "until", time.Now().Unix()-1).Err())
	require.Equal(t, 1, read().Stage)
	finish(1, "ok")
	require.Equal(t, -1, g.groupErrorRouting(ctx, &group).rank[1])
	finish(1, "上游 HTTP 503")
	require.Equal(t, stats{Stage: 1, GroupTotal: 25, GroupFailed: 5}, read(), "a tolerated trial failure resets consecutive successes")
	for range 3 {
		finish(1, "ok")
	}
	require.Equal(t, stats{GroupTotal: 28, GroupFailed: 5}, read())
	p.GroupMaxPercent = 0
	configure()
	require.Zero(t, cache.Exists(ctx, groupErrorKeys(group)...).Val())
}

func TestGroupErrorMonitor(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer cache.Close()
	g := openAIResetTestScheduler(0).service
	bridge := QualityBridge{gateway: g, cache: cache}
	group := int64(8)
	p := q.DefaultErrorPolicy()
	p.Enabled = true
	target := q.MonitorTarget{Target: q.Target{Point: q.Point{Group: group}}, Plan: q.MonitorPlan{Group: group, Enabled: true, Errors: p}, Members: []q.MonitorMember{{ID: 1, Available: true}, {ID: 2, Available: true}}}
	require.NoError(t, bridge.syncErrorPolicies(ctx, map[string]q.MonitorTarget{"a": target}))
	other := openAIResetTestScheduler(0).service
	require.NoError(t, other.loadMonitorActions(ctx, cache))
	account := &Account{ID: 1, Platform: PlatformOpenAI, Priority: 1, Concurrency: 10, Schedulable: true, Status: StatusActive, Type: AccountTypeAPIKey, GroupIDs: []int64{group}}
	a2 := *account
	a2.ID = 2
	a2.Priority = 100
	other.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{*account, a2}}
	other.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{"bound": 1}}
	begin := func(a *Account) *ErrorAttempt {
		t.Helper()
		attempt, ok := g.BeginErrorAttempt(ctx, &group, a, "")
		require.True(t, ok)
		require.NotNil(t, attempt)
		return attempt
	}
	type stats struct {
		Stage, Total, Failed, Samples, Wins int
		Last                                bool
		Until                               int64
	}
	read := func(id int64) stats {
		t.Helper()
		data, err := bridge.ErrorStats(ctx, group, 0)
		require.NoError(t, err)
		var row stats
		require.NoError(t, json.Unmarshal(data[id], &row))
		return row
	}
	advance := func() {
		t.Helper()
		require.NoError(t, cache.HSet(ctx, routeKey(group)+":1", "until", time.Now().Unix()-1).Err())
		require.Equal(t, 1, read(1).Stage)
	}
	finish := func(n int, ok bool) {
		t.Helper()
		var err error
		if !ok {
			err = &UpstreamFailoverError{StatusCode: 503, SkipAccountCooldown: true}
		}
		for i := 0; i < n; i++ {
			begin(account).Finish(ctx, &OpenAIForwardResult{}, err)
		}
	}
	old := begin(account)
	require.True(t, old.Managed(account).groupErrorManaged)
	require.False(t, account.groupErrorManaged)
	finish(3, false)
	row := read(1)
	require.Equal(t, -1, row.Stage)
	require.Equal(t, 3, row.Failed)
	require.InDelta(t, time.Now().Unix()+60, row.Until, 2)
	_, ok := other.BeginErrorAttempt(ctx, &group, account, "")
	require.False(t, ok)
	for _, hash := range []string{"bound", ""} {
		chosen, err := other.SelectAccountForModel(ctx, &group, hash, "gpt-5")
		require.NoError(t, err)
		require.Equal(t, int64(2), chosen.ID)
	}
	otherGroup := int64(9)
	unmanaged, ok := g.BeginErrorAttempt(ctx, &otherGroup, account, "")
	require.True(t, ok)
	require.Nil(t, unmanaged)
	require.Zero(t, read(2).Failed)
	advance()
	old.Finish(ctx, &OpenAIForwardResult{}, nil)
	require.Zero(t, read(1).Samples)
	require.Equal(t, -1, routing(g.withMonitorRouting(ctx, &group, "")).rank[1])
	trial := begin(account)
	_, ok = other.BeginErrorAttempt(ctx, &group, account, "")
	require.False(t, ok)
	trial.Finish(ctx, nil, &UpstreamFailoverError{StatusCode: 429})
	require.Equal(t, -1, read(1).Stage)
	advance()
	finish(3, true)
	require.Equal(t, 2, read(1).Stage)
	finish(3, true)
	finish(2, false)
	require.Equal(t, 1, read(1).Stage)
	for i, n := range []int{3, 10, 20, 20} {
		finish(n, true)
		require.Equal(t, []int{2, 3, 4, 0}[i], read(1).Stage)
	}
	finish(3, false)
	advance()
	finish(3, true)
	finish(10, true)
	require.Equal(t, 3, read(1).Stage)
	pending := begin(account)
	finish(3, true)
	finish(2, false)
	require.Equal(t, 2, read(1).Stage)
	_, ok = other.BeginErrorAttempt(ctx, &group, account, "")
	require.False(t, ok)
	pending.finish("ok")
	require.Zero(t, read(1).Samples)
	_, err := bridge.ErrorStats(ctx, group, 1)
	require.NoError(t, err)
	require.Equal(t, 1, account.Priority)
	require.Equal(t, 10, account.Concurrency)
	for i := 0; i < 5; i++ {
		finish(1, true)
		finish(1, false)
	}
	require.Equal(t, -1, read(1).Stage)
	for i := 0; i < 3; i++ {
		begin(&a2).finish("上游 HTTP 503")
	}
	last := routing(g.withMonitorRouting(ctx, &group, "")).last
	require.Equal(t, int64(1), last)
	require.True(t, read(1).Last)
	only := begin(account)
	_, ok = other.BeginErrorAttempt(ctx, &group, account, "")
	require.False(t, ok)
	only.finish("ok")
	require.Equal(t, -1, read(1).Stage)
	_, err = bridge.ErrorStats(ctx, group, 1)
	require.NoError(t, err)
	require.Zero(t, read(1).Stage)
	require.False(t, read(2).Last)
	media := begin(account)
	other.FinishMediaAttempt(8, 1, media.Token(), false, 503)
	other.FinishMediaAttempt(8, 1, media.Token(), false, 503)
	require.Equal(t, 1, read(1).Failed)
	require.NoError(t, bridge.syncErrorPolicies(ctx, nil))
	require.Zero(t, cache.HLen(ctx, routeKey(group)).Val())
}
func TestGroupErrorRecoveryFullFallsBackToTrial(t *testing.T) {
	for _, advanced := range []string{"false", "true"} {
		t.Run("advanced="+advanced, func(t *testing.T) {
			ctx := t.Context()
			group := int64(8)
			g := openAIResetTestScheduler(0).service
			g.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService(advanced)
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			g.cfg.Gateway.Scheduling.LoadBatchEnabled = true
			g.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{})
			g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
			cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
			defer cache.Close()
			bridge := QualityBridge{gateway: g, cache: cache}
			p := q.DefaultErrorPolicy()
			p.Enabled, p.Consecutive = true, 1
			target := q.MonitorTarget{Target: q.Target{Point: q.Point{Group: group}}, Plan: q.MonitorPlan{Enabled: true, Errors: p}}
			var accounts []Account
			for i, host := range []string{"recovering", "cooling", "stopped", "trial"} {
				id := int64(i + 1)
				accounts = append(accounts, Account{ID: id, GroupIDs: []int64{group}, Platform: PlatformOpenAI,
					Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1000,
					Credentials: map[string]any{"base_url": "https://" + host + ".invalid"}})
				target.Members = append(target.Members, q.MonitorMember{ID: id, Available: true})
			}
			g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: accounts}
			require.NoError(t, bridge.syncErrorPolicies(ctx, map[string]q.MonitorTarget{"source": target}))
			g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorLow, 2: q.MonitorTrial, 3: q.MonitorStop, 4: q.MonitorTrial}}, nil, nil)
			for _, a := range accounts[:2] {
				attempt, ok := g.BeginErrorAttempt(ctx, &group, &a, "")
				require.True(t, ok)
				attempt.finish("503")
			}
			require.NoError(t, cache.HSet(ctx, routeKey(group)+":1", "until", time.Now().Unix()-1).Err())
			_, err := bridge.ErrorStats(ctx, group, 0)
			require.NoError(t, err)
			held, ok := g.BeginErrorAttempt(ctx, &group, &accounts[0], "")
			require.True(t, ok)
			defer held.finish("ok")

			// Reproduce the handler loop: admission refuses the only ordinary
			// candidate. Reselect with that ID excluded on the same request.
			ctx = withRequestAccountFailoverAccounts(ctx, accounts)
			excluded := map[int64]struct{}{}
			pick := func(want int64) *Account {
				t.Helper()
				result, decision, err := g.SelectAccountWithScheduler(ctx, &group, "", "", "gpt-5", excluded, OpenAIUpstreamTransportAny, false)
				require.NoError(t, err)
				require.Equal(t, want, result.Account.ID)
				require.Equal(t, want, decision.SelectedAccountID)
				result.ReleaseFunc()
				return result.Account
			}
			_, ok = g.BeginErrorAttempt(ctx, &group, pick(1), "")
			require.False(t, ok)
			excluded[1] = struct{}{}
			attempt, ok := g.BeginErrorAttempt(ctx, &group, pick(4), "")
			require.True(t, ok)
			attempt.finish("ok")
			excluded[4] = struct{}{}
			_, _, err = g.SelectAccountWithScheduler(ctx, &group, "", "", "gpt-5", excluded, OpenAIUpstreamTransportAny, false)
			require.ErrorIs(t, err, ErrNoAvailableAccounts, "cooldown and explicit stop must still apply")
		})
	}
}

func TestGroupErrorClassification(t *testing.T) {
	for _, err := range []error{context.Canceled, ErrInsufficientBalance, &UpstreamFailoverError{StatusCode: 400}, &UpstreamFailoverError{StatusCode: 503, Stage: GatewayFailureStageAccountAuth}, &UpstreamFailoverError{StatusCode: 503, Scope: GatewayFailureScopeRequest}} {
		require.Empty(t, errorOutcome(err))
	}
	for _, err := range []error{context.DeadlineExceeded, ErrOpenAIUpstreamStreamTruncated, &UpstreamFailoverError{StatusCode: 503, SkipAccountCooldown: true}, &OpenAIImagesUpstreamError{StatusCode: 429}} {
		require.NotEmpty(t, errorOutcome(err))
	}
}

func TestGroupErrorRecoveryRespectsHealthyBinding(t *testing.T) {
	for _, advanced := range []string{"false", "true"} {
		t.Run("advanced="+advanced, func(t *testing.T) {
			ctx := t.Context()
			group := int64(8)
			g := openAIResetTestScheduler(0).service
			// Keep the unbound control deterministic when both healthy accounts qualify.
			g.cfg.Gateway.OpenAIWS.LBTopK = 1
			g.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService(advanced)
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			g.cfg.Gateway.Scheduling.LoadBatchEnabled = true
			g.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{})
			g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{}}
			cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
			defer cache.Close()
			b := QualityBridge{gateway: g, cache: cache}
			p := q.DefaultErrorPolicy()
			p.Enabled, p.Consecutive = true, 1
			target := q.MonitorTarget{Target: q.Target{Point: q.Point{Group: group}}, Plan: q.MonitorPlan{Enabled: true, Errors: p}}
			var accounts []Account
			for i, host := range []string{"recovering", "healthy", "bound"} {
				id := int64(i + 1)
				accounts = append(accounts, Account{ID: id, GroupIDs: []int64{group}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1000, Priority: i + 1, Credentials: map[string]any{"base_url": "https://" + host + ".invalid"}})
				target.Members = append(target.Members, q.MonitorMember{ID: id, Available: true})
			}
			g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: accounts}
			require.NoError(t, b.syncErrorPolicies(ctx, map[string]q.MonitorTarget{"source": target}))
			attempt, ok := g.BeginErrorAttempt(ctx, &group, &accounts[0], "")
			require.True(t, ok)
			attempt.finish("503")
			require.True(t, routing(g.withMonitorRouting(ctx, &group, "")).skipSticky(1))
			require.NoError(t, cache.HSet(ctx, routeKey(group)+":1", "until", time.Now().Unix()-1).Err())
			_, err := b.ErrorStats(ctx, group, 0)
			require.NoError(t, err)
			pick := func(hash string, want int64) {
				t.Helper()
				result, _, err := g.SelectAccountWithScheduler(ctx, &group, "", hash, "gpt-5", nil, OpenAIUpstreamTransportAny, false)
				require.NoError(t, err)
				require.Equal(t, want, result.Account.ID)
				result.ReleaseFunc()
			}
			require.NoError(t, g.setStickySessionAccountID(ctx, &group, "bound", 3, openaiStickySessionTTL))
			pick("bound", 3)
			pick("", 1)
			g.installMonitorActions(q.MonitorActions{group: {1: q.MonitorTrial}}, nil, nil)
			key := "regular"
			for routing(g.withMonitorRouting(ctx, &group, key)).preferCacheTrial {
				key += "a"
			}
			require.NoError(t, g.setStickySessionAccountID(ctx, &group, key, 3, openaiStickySessionTTL))
			r := routing(g.withMonitorRouting(ctx, &group, key))
			require.Equal(t, -1, r.rank[1])
			require.True(t, r.stopped(1))
			require.False(t, r.skipSticky(3))
			pick(key, 3)
			pick("", 2)
		})
	}
}
