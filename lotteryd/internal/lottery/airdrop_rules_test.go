package lottery

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAirdropLotteryConfigurationValidation(t *testing.T) {
	base := AirdropConfig{Name: "Instant", Mode: "daily", StartTime: "09:00", EndTime: "18:00", StaySeconds: 60, Prizes: []AirdropPrize{{ItemID: 1, Name: "Supply", PrizeType: PrizeItem, Value: 1, Stock: 2}}}
	require.NoError(t, base.Validate())
	for _, change := range []func(*AirdropConfig){
		func(c *AirdropConfig) { c.MaxParticipants = -1 },
		func(c *AirdropConfig) { c.MaxWinsPerUser = -1 },
		func(c *AirdropConfig) { c.MaxWinsPerUser = 1000001 },
		func(c *AirdropConfig) { c.MaxSearchesPerUser = -1 },
		func(c *AirdropConfig) { c.MaxSearchesPerUser = 1000001 },
		func(c *AirdropConfig) { c.ExtraSearchCost = &AirdropEntryCost{Kind: "points", Quantity: -1} },
		func(c *AirdropConfig) {
			c.Prizes = []AirdropPrize{{Name: "Balance", PrizeType: PrizeBalance, Value: 1, Stock: 1}}
		},
		func(c *AirdropConfig) { c.RepeatPolicy = "invalid" },
		func(c *AirdropConfig) { c.ConditionMatch = "invalid" },
		func(c *AirdropConfig) { c.Visibility.Mode = "invalid" },
		func(c *AirdropConfig) { c.AutoBonusPercent = -1 },
		func(c *AirdropConfig) {
			c.Conditions = []ConditionDef{{Dimension: DimensionPointsSpend, Threshold: 1.5, BonusMode: BonusNone}}
		},
		func(c *AirdropConfig) {
			c.Prizes = []AirdropPrize{{Name: "Code", PrizeType: PrizeRedeemCode, Value: 5, Stock: 2}}
		},
		func(c *AirdropConfig) { c.Prizes = append(c.Prizes, AirdropPrize{ItemID: 1, Quantity: 1}) },
	} {
		c := base
		change(&c)
		require.Error(t, c.Validate())
	}
}
