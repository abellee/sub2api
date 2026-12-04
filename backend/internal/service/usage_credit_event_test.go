package service

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestUsageCreditEventUsesActuallyChargedAmount(t *testing.T) {
	p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 0.12713218000000001}, APIKey: &APIKey{ID: 3}}
	cmd := &UsageBillingCommand{RequestID: "request", APIKeyID: 3, BalanceCost: 0.12713218}
	data := billingEventData(cmd, p)
	require.Equal(t, "0.12713218", data["usage_credit_cost"])
	cmd.BalanceCost = 0
	data = billingEventData(cmd, p)
	require.Equal(t, "0", data["usage_credit_cost"])
}
