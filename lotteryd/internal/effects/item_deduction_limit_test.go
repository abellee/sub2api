package effects

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestItemDeductionLimitValidation(t *testing.T) {
	for _, limit := range []ItemDeductionLimit{{"1", 1, "hour"}, {"0.00000001", 2, "day"}, {"1000000", 87600, "hour"}, {"1", 3650, "day"}} {
		require.NoError(t, (ItemUsageScope{DeductionLimit: &limit}).Validate())
	}
	for _, limit := range []ItemDeductionLimit{{"0", 1, "hour"}, {"-1", 1, "hour"}, {"0.000000001", 1, "hour"}, {"1000001", 1, "day"}, {"NaN", 1, "day"}, {"1", 0, "hour"}, {"1", -1, "hour"}, {"1", 87601, "hour"}, {"1", 3651, "day"}, {"1", 1, "minute"}} {
		require.Error(t, (ItemUsageScope{DeductionLimit: &limit}).Validate(), "%+v", limit)
	}
	limit := ItemDeductionLimit{Amount: "1", Duration: 2, Unit: "hour"}
	require.Equal(t, 2*time.Hour, limit.Window())
	limit.Unit = "day"
	require.Equal(t, 48*time.Hour, limit.Window())
}

func TestMultipleDeductionLimitsAndLegacyCompatibility(t *testing.T) {
	legacy := ItemDeductionLimit{Amount: "1", Duration: 5, Unit: "hour"}
	limits := []ItemDeductionLimit{legacy, {Amount: "2", Duration: 12, Unit: "hour"}}
	scope := ItemUsageScope{DeductionLimits: limits}
	require.NoError(t, scope.Validate())
	require.Equal(t, limits, scope.EffectiveDeductionLimits())
	require.Equal(t, []ItemDeductionLimit{legacy}, (ItemUsageScope{DeductionLimit: &legacy}).EffectiveDeductionLimits())
	scope.DeductionLimit = &legacy
	require.Len(t, scope.EffectiveDeductionLimits(), 2)
	scope.DeductionLimits = []ItemDeductionLimit{}
	require.Empty(t, scope.EffectiveDeductionLimits())
	scope.DeductionLimits = make([]ItemDeductionLimit, 21)
	for i := range scope.DeductionLimits {
		scope.DeductionLimits[i] = legacy
	}
	require.Error(t, scope.Validate())
	scope.DeductionLimits = []ItemDeductionLimit{{Amount: "1", Duration: 0, Unit: "hour"}}
	require.Error(t, scope.Validate())
}
