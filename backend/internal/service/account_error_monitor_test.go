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
	other.loadErrorPolicies(ctx, cache)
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
	require.True(t, routing(g.withMonitorRouting(ctx, &group, "")).trial)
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
func TestGroupErrorClassification(t *testing.T) {
	for _, err := range []error{context.Canceled, ErrInsufficientBalance, &UpstreamFailoverError{StatusCode: 400}, &UpstreamFailoverError{StatusCode: 503, Stage: GatewayFailureStageAccountAuth}, &UpstreamFailoverError{StatusCode: 503, Scope: GatewayFailureScopeRequest}} {
		require.Empty(t, errorOutcome(err))
	}
	for _, err := range []error{context.DeadlineExceeded, ErrOpenAIUpstreamStreamTruncated, &UpstreamFailoverError{StatusCode: 503, SkipAccountCooldown: true}, &OpenAIImagesUpstreamError{StatusCode: 429}} {
		require.NotEmpty(t, errorOutcome(err))
	}
}
