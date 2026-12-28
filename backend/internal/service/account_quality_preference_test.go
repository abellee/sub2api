package service

import (
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/stretchr/testify/require"
)

func TestQualityMonitorMetricWeights(t *testing.T) {
	require.Equal(t, 70., monitorEvidence{}.score())
	e := monitorEvidence{outputs: 100, followups: 80, cache: 1, first: 100, medianMS: 5000}
	require.Equal(t, 89.5, e.score())
	weak := e
	weak.cache = .6
	require.Equal(t, 40., e.score()-weak.score())
	weak = e
	weak.outputs, weak.failed = 90, 10
	require.Equal(t, 30., e.score()-weak.score())
	weak = e
	weak.slow = 50
	weak.medianMS = 15000
	require.Less(t, weak.score(), e.score())
	weak = e
	weak.followups = 1
	weak.cache = 0
	require.Greater(t, weak.score(), 70.)
}

func TestQualityMonitorNewSessionShares(t *testing.T) {
	group, child := int64(8), int64(9)
	g := openAIResetTestScheduler(0).service
	now := time.Now().Unix()
	ratings := q.MonitorRatings{group: {"m": {1: {Score: 65, Through: now}, 2: {Score: 85, Through: now}}}}
	g.installMonitorActions(nil, map[int64]int64{child: group}, nil, ratings)
	require.Empty(t, g.monitorRatings(&group, "other"))
	require.Equal(t, ratings[group]["m"], g.monitorRatings(&child, "m"))
	a, b := &Account{ID: 1, Priority: 1}, &Account{ID: 2, Priority: 1}
	choose := func(actions map[int64]string, recovery errorRouting) int64 {
		pool := []*Account{a, b}
		preferMonitorAccount(pool, monitorAccountLoad, g.monitorRatings(&group, "m"), actions, recovery, openAILegacyUpstreamRateOrder{})
		return pool[0].ID
	}
	var preferred int
	for range 10000 {
		if choose(nil, errorRouting{}) == 2 {
			preferred++
		}
	}
	require.InDelta(t, 7310, preferred, 300)
	for range 100 {
		require.Equal(t, int64(1), choose(map[int64]string{2: q.MonitorLow}, errorRouting{}))
		require.Equal(t, int64(1), choose(nil, errorRouting{rank: map[int64]int{2: 90}}))
	}
	b.Priority = 2
	for range 100 {
		require.Equal(t, int64(1), choose(nil, errorRouting{}))
	}
	require.Zero(t, ratingDelta(ratings[group]["m"][2], now+180))
}

func TestQualityMonitorHealthyStickyBeatsRating(t *testing.T) {
	group := int64(8)
	g := openAIResetTestScheduler(0).service
	a := Account{ID: 1, GroupIDs: []int64{group}, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true, Concurrency: 1}
	b := a
	b.ID = 2
	g.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{a, b}}
	g.cache = &schedulerTestGatewayCache{sessionBindings: map[string]int64{"bound": 1}}
	now := time.Now().Unix()
	g.installMonitorActions(nil, nil, nil, q.MonitorRatings{group: {"gpt-5.1": {1: {Through: now}, 2: {Through: now, Score: 99}}}})
	require.NoError(t, g.setStickySessionAccountID(t.Context(), &group, "bound", 1, openaiStickySessionTTL))
	for range 20 {
		got, err := g.SelectAccountForModel(t.Context(), &group, "bound", "gpt-5.1")
		require.NoError(t, err)
		require.Equal(t, int64(1), got.ID)
	}
}
