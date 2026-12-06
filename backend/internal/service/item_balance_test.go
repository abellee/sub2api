package service

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestItemBalanceValidation(t *testing.T) {
	r := ItemBalanceRequest{EffectID: "item-balance/one", EventID: "event", UserID: 2, ItemID: 7, Amount: "0.00000001"}
	require.NoError(t, r.Validate())
	for _, amount := range []string{"0", "-1", "1e2", "1000001", "0.000000001", ""} {
		r.Amount = amount
		require.Error(t, r.Validate(), amount)
	}
	r.Amount = "1000000"
	require.NoError(t, r.Validate())
	r.UserID = 0
	require.Error(t, r.Validate())
}
