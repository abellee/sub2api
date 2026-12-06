package effects

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestLongContextScopeRequiresKnownLongRequestAndOtherConditions(t *testing.T) {
	scope := ItemUsageScope{LongContextOnly: true, Models: []string{"model"}}
	require.NoError(t, scope.Validate())
	for _, flag := range []string{"", "false", "1", "TRUE", "true"} {
		require.Equal(t, flag == "true", scope.Matches(map[string]string{"model": "model", "long_context_billing_applied": flag}))
	}
	require.False(t, scope.Matches(map[string]string{"model": "other", "long_context_billing_applied": "true"}))
	require.True(t, (ItemUsageScope{}).Matches(nil))
}

func TestBalanceAmountUsesWalletPrecision(t *testing.T) {
	for _, value := range []string{"0", "-1", "NaN", "1000001", "0.000000001", "1e2", ""} {
		require.Error(t, ValidateBalance(value), value)
	}
	for _, value := range []string{"0.00000001", "1.12345678", "1000000"} {
		require.NoError(t, ValidateBalance(value), value)
	}
}
