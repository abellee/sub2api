package lottery

import (
	"github.com/stretchr/testify/require"
	"math"
	"testing"
	"time"
)

func TestParticipationPointsAlwaysRequiredWithoutBonus(t *testing.T) {
	balance := int64(9)
	u := &UserUsage{PointsBalance: &balance, TotalRecharged: new(float64)}
	*u.TotalRecharged = 100
	a := Activity{ConditionMatch: MatchAny, Conditions: []ConditionDef{{Dimension: DimensionPointsSpend, Threshold: 10, BonusMode: BonusNone}, {Dimension: DimensionHistoricalRecharge, Threshold: 1, BonusMode: BonusNone}}}
	e := a.Evaluate(u, time.Now())
	require.False(t, e.Eligible)
	require.Equal(t, "积分不足", e.Reason)
	balance = 10
	require.True(t, a.Evaluate(u, time.Now()).Eligible)
	a.Conditions = a.Conditions[:1]
	require.True(t, a.Evaluate(u, time.Now()).Eligible)
	a.Conditions = append(a.Conditions, ConditionDef{Dimension: DimensionPointsSpend, Threshold: 2, BonusMode: BonusNone})
	require.False(t, a.Evaluate(u, time.Now()).Eligible)
	balance = 12
	require.True(t, a.Evaluate(u, time.Now()).Eligible)
	require.EqualValues(t, 12, ParticipationPoints(a.Conditions))
	for _, n := range []float64{0, -1, 1.5, math.NaN(), math.Inf(1), 1000000000001} {
		require.Error(t, (ConditionDef{Dimension: DimensionPointsSpend, Threshold: n, BonusMode: BonusNone}).validate())
	}
	require.Error(t, (ConditionDef{Dimension: DimensionPointsSpend, Threshold: 1, BonusMode: BonusAuto}).validate())
}

func TestItemPrizeValidatesLibrarySelectionAndIntegerQuantity(t *testing.T) {
	p := Prize{PrizeType: PrizeItem, ItemID: 1, Value: 2, Stock: 1}
	require.NoError(t, p.Validate())
	for _, n := range []float64{0, -1, 1.5, 1000001, math.NaN(), math.Inf(1)} {
		p.Value = n
		require.Error(t, p.Validate())
	}
	p.Value = 2
	p.ItemID = 0
	require.Error(t, p.Validate())
}
