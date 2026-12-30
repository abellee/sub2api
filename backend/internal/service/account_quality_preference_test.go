package service

import (
	"strconv"
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/scheduling"
	"github.com/stretchr/testify/require"
)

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
	a.Platform, a.Type = PlatformOpenAI, AccountTypeOAuth
	b.Platform, b.Type = PlatformOpenAI, AccountTypeAPIKey
	for range 100 {
		require.Equal(t, a.ID, choose(nil, errorRouting{oauthFirst: true}))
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

func TestQualityMonitorCacheSmoothing(t *testing.T) {
	t.Setenv("SCHEDULERD_MODE_FILE", "")
	t.Setenv("SCHEDULERD_MODE", "off")
	key := scheduling.Key{Group: 27, Account: 1, Model: "m"}
	target := q.MonitorTarget{Plan: q.MonitorPlan{TimedCache: q.TimedCachePolicy{MinSamples: 20, Low: 85}}, Members: []q.MonitorMember{{ID: 1}, {ID: 2}}}
	plan := func(through int64, samples int, hits int64, old *monitorPreferences) *monitorPreferences {
		req := scheduling.Request{Through: through, Accounts: []scheduling.Evidence{{Key: key}}}
		return planSourcePreferences(t.Context(), req, map[scheduling.Key]*sourceCacheTotals{key: {target: target, indices: map[int64]int{1: 0}, samples: samples, hits: hits, inputs: 100}}, old)
	}
	small := plan(60, 19, 100, nil)
	require.Empty(t, small.cacheRates)
	require.Equal(t, 70., small.groups[27][1]["m"].Score)
	good := plan(120, 20, 96, small)
	require.Equal(t, good.groups[27][1]["m"], good.groups[27][2]["m"])
	dip := plan(180, 20, 80, good)
	require.InDelta(t, .92, dip.cacheRates[key], 1e-9)
	require.Less(t, dip.groups[27][1]["m"].Score, good.groups[27][1]["m"].Score)
	require.Equal(t, .80, plan(300, 20, 80, good).cacheRates[key])
	require.Empty(t, plan(180, 0, 0, good).cacheRates)
}

func TestQualityMonitorSourceShares(t *testing.T) {
	group := int64(27)
	now := time.Now().Unix()
	s := openAIResetTestScheduler(0)
	s.service.cfg.Gateway.OpenAIWS.LBTopK = 2
	accounts := []*Account{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}
	ratings := q.MonitorRatings{group: {"m": {}}}
	for _, a := range accounts {
		ratings[group]["m"][a.ID] = q.MonitorRating{Through: now, Score: 86, SourceID: 1}
	}
	ratings[group]["m"][4] = q.MonitorRating{Through: now, Score: 76, SourceID: 4}
	s.service.installMonitorActions(nil, nil, nil, ratings)
	var legacy, advanced int
	for i := range 5000 {
		pool := append([]*Account(nil), accounts...)
		preferMonitorAccount(pool, monitorAccountLoad, ratings[group]["m"], nil, errorRouting{}, openAILegacyUpstreamRateOrder{})
		if pool[0].ID != 4 {
			legacy++
		}
		req := OpenAIAccountScheduleRequest{GroupID: &group, RequestedModel: "m", SessionHash: strconv.Itoa(i)}
		plan := s.buildOpenAIAccountLoadPlan(t.Context(), req, accounts, nil)
		if plan.selectionOrder[0].account.ID != 4 {
			advanced++
		}
	}
	require.InDelta(t, .6225, float64(legacy)/5000, .04)
	require.InDelta(t, .60, float64(advanced)/5000, .04)
	req := OpenAIAccountScheduleRequest{GroupID: &group, RequestedModel: "m"}
	plan := s.buildOpenAIAccountLoadPlan(t.Context(), req, accounts, map[int64]*AccountLoadInfo{4: {LoadRate: 60}})
	for _, c := range plan.selectionOrder {
		require.NotEqual(t, int64(4), c.account.ID)
	}
	s.service.cfg.Gateway.OpenAIWS.LBTopK = 4
	plan = s.buildOpenAIAccountLoadPlan(t.Context(), req, accounts, nil)
	require.Len(t, plan.selectionOrder, 4)
	require.NotEqual(t, plan.selectionOrder[0].cacheSource, plan.selectionOrder[1].cacheSource)
}
