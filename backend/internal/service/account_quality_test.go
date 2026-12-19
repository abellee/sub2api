package service

import (
	"context"
	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestQualityScope(t *testing.T) {
	g := &OpenAIGatewayService{}
	group := int64(2)
	ctx := WithQualityProtocol(context.Background(), "responses")
	req := OpenAIAccountScheduleRequest{GroupID: &group, RequestedModel: "m"}
	p := q.Point{Group: group, Account: 9, Model: "m", Protocol: "responses"}
	snap := qualitySnapshot{p: q.Rank{Point: p, Excluded: true, Until: time.Now().Unix() + 60}}
	g.quality.Store(&snap)
	_, ok := g.qualityRank(ctx, req, 9)
	require.True(t, ok)
	original := map[int64]struct{}{1: {}}
	copyIDs := g.qualityExclusions(ctx, &group, "m", original)
	require.Len(t, copyIDs, 2)
	require.Len(t, original, 1)
	require.Empty(t, g.qualityExclusions(ctx, &group, "m2", nil))
	_, ok = g.qualityRank(WithQualityProtocol(ctx, "chat"), req, 9)
	require.False(t, ok)
	snap[p] = q.Rank{Point: p, Until: 1, Excluded: true}
	require.Empty(t, g.qualityExclusions(ctx, &group, "m", nil))
}
func TestQualityPrefersStrongAccount(t *testing.T) {
	s := openAIResetTestScheduler(0)
	group := int64(2)
	req := OpenAIAccountScheduleRequest{GroupID: &group, RequestedModel: "m"}
	ctx := WithQualityProtocol(context.Background(), "responses")
	scores := qualitySnapshot{}
	var accounts []*Account
	for id, score := range map[int64]float64{1: 15, 2: 95} {
		p := q.Point{Group: group, Account: id, Model: "m", Protocol: "responses"}
		scores[p] = q.Rank{Point: p, Score: score, Boost: 4, Until: time.Now().Unix() + 60}
		accounts = append(accounts, &Account{ID: id})
	}
	s.service.quality.Store(&scores)
	rated := openAIPlanScores(s.buildOpenAIAccountLoadPlan(ctx, req, accounts, nil))
	require.Greater(t, rated[2], rated[1])
	base := openAIPlanScores(s.buildOpenAIAccountLoadPlan(context.Background(), req, accounts, nil))
	require.Equal(t, base[2], base[1])
}
func TestQualityAttempts(t *testing.T) {
	stats := map[int64]*q.Live{1: {}, 2: {}, 3: {}}
	get := func(id int64) *q.Live { return stats[id] }
	attempts := []AccountFailoverAttempt{{Result: "failed", AccountID: 1, StatusCode: 502}, {Result: "failed", AccountID: 2, StatusCode: 400}, {Result: "canceled", AccountID: 3, StatusCode: 499}}
	countQualityAttempts(attempts, 499, "client", "request", "", false, get)
	require.Equal(t, 1, stats[1].Failures)
	require.Equal(t, 1, stats[2].Unknown)
	require.Equal(t, 1, stats[3].Client)
	require.Zero(t, stats[3].Failures)
	require.Equal(t, 1, stats[3].Retries)
}

func TestQualityPassiveCancelsRunningProbes(t *testing.T) {
	p := q.Point{Group: 94, Model: "test", Account: 148, Protocol: "responses"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := QualityBridge{probes: map[q.Point]qualityWorker{p: {ctx, cancel}}}
	c := q.Config{Plans: []q.Plan{{Model: p.Model, Group: p.Group, Protocol: p.Protocol, Enabled: true}}}
	b.stopDisabled(c)
	require.NoError(t, ctx.Err())
	c.Plans[0].PassiveOnly = true
	b.stopDisabled(c)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Empty(t, b.probes)
}
