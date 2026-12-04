package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageEffectReceiptValidation(t *testing.T) {
	for _, kind := range []string{"points", "item", "cost"} {
		t.Run(kind, func(t *testing.T) {
			receipt := UsageEffectWrite{UserID: 2, APIKeyID: 3, RequestID: "request", UsageEffect: UsageEffect{EffectID: "event/rule", EventID: "event", Kind: kind, ItemID: 4, Value: "10"}}
			before, after := "0.10000000", "0.08000000"
			if kind == "cost" {
				receipt.Value, receipt.CostBefore, receipt.CostAfter = "8折", &before, &after
			}
			require.NoError(t, receipt.Validate())
			receipt.UserID = 0
			require.ErrorIs(t, receipt.Validate(), ErrUsageEffectInvalid)
			receipt.UserID = 2
			if kind == "cost" {
				for _, invalid := range []string{"NaN", "Infinity", "-1", "0.100000001", "1e-8"} {
					receipt.CostAfter = &invalid
					require.ErrorIs(t, receipt.Validate(), ErrUsageEffectInvalid)
				}
			} else {
				receipt.Value = "1000000000000"
				require.NoError(t, receipt.Validate())
				for _, invalid := range []string{"0", "-10", "1.5", "NaN", "10 points"} {
					receipt.Value = invalid
					require.ErrorIs(t, receipt.Validate(), ErrUsageEffectInvalid)
				}
			}
		})
	}
}
