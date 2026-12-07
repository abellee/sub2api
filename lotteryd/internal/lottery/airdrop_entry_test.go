package lottery

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAirdropEntryCostValidationAndLegacyConversion(t *testing.T) {
	for _, cost := range []AirdropEntryCost{{Kind: "none"}, {Kind: "points", Quantity: 10}, {Kind: "item", ItemID: 7, Quantity: 2}} {
		require.NoError(t, cost.Validate())
	}
	for _, cost := range []AirdropEntryCost{{Kind: "points", Quantity: 0}, {Kind: "item", Quantity: 1}, {Kind: "item", ItemID: 7, Quantity: -1}, {Kind: "none", Quantity: 1}, {Kind: "balance", Quantity: 2}} {
		require.Error(t, cost.Validate())
	}
	c := AirdropConfig{Conditions: []ConditionDef{{Dimension: DimensionPointsSpend, Threshold: 10, BonusMode: BonusNone}, {Dimension: DimensionRegisteredDays, MinRegisteredDays: 1, BonusMode: BonusNone}}}
	c.NormalizeEntryCosts()
	require.Equal(t, int64(10), c.EntryCost.Quantity)
	require.Len(t, c.Conditions, 1)
	require.Equal(t, c.EntryCostFor(0), c.EntryCostFor(2))
	c.ReentryCost = &AirdropEntryCost{Kind: "none"}
	require.Equal(t, "points", c.EntryCostFor(2).Kind)
}

func TestAirdropSearchAllowanceAndExtraCost(t *testing.T) {
	c := AirdropConfig{EntryCost: &AirdropEntryCost{Kind: "points", Quantity: 3}, ReentryCost: &AirdropEntryCost{Kind: "points", Quantity: 5}}
	require.True(t, c.CanSearch(100))
	c.MaxSearchesPerUser = 2
	require.True(t, c.CanSearch(1))
	require.False(t, c.CanSearch(2))
	require.EqualValues(t, 3, c.EntryCostFor(0).Quantity)
	require.EqualValues(t, 3, c.EntryCostFor(1).Quantity)
	c.AllowExtraSearch = true
	require.True(t, c.CanSearch(2))
	require.Equal(t, "none", c.EntryCostFor(2).Kind)
	c.ExtraSearchCost = &AirdropEntryCost{Kind: "points", Quantity: 10}
	require.EqualValues(t, 10, c.EntryCostFor(2).Quantity)
	c.ExtraSearchCost = &AirdropEntryCost{Kind: "item", ItemID: 7, Quantity: 2}
	require.Equal(t, *c.ExtraSearchCost, c.EntryCostFor(3))
	c.MaxSearchesPerUser = 0
	require.EqualValues(t, 3, c.EntryCostFor(3).Quantity)
}
