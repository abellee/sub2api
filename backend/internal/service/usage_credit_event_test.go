package service

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"lotteryd/api/events"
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

func TestBillingEventUsesUsageDisplayFieldsForItemScope(t *testing.T) {
	groupID := int64(174)
	mode := "image"
	p := &postUsageBillingParams{Cost: &CostBreakdown{}, APIKey: &APIKey{ID: 3}, GameplayUsage: &UsageLog{Model: "mapped-model", RequestedModel: "requested-model", RequestType: RequestTypeWSV2, BillingMode: &mode, GroupID: &groupID}}
	data := billingEventData(&UsageBillingCommand{Model: "billing-model"}, p)
	require.Equal(t, "requested-model", data["model"])
	require.Equal(t, "ws_v2", data["request_type"])
	require.Equal(t, "image", data["billing_mode"])
	require.Equal(t, "174", data["group_id"])
	p.GameplayUsage = &UsageLog{Model: "legacy-model", Stream: true}
	data = billingEventData(&UsageBillingCommand{}, p)
	require.Equal(t, "legacy-model", data["model"])
	require.Equal(t, "stream", data["request_type"])
	require.Equal(t, "token", data["billing_mode"])
}

func TestBillingEventCarriesCacheCountersAndOnlyKnownFirstTokenTime(t *testing.T) {
	p := &postUsageBillingParams{Cost: &CostBreakdown{}, APIKey: &APIKey{ID: 3}}
	cmd := &UsageBillingCommand{InputTokens: 60, CacheReadTokens: 20, CacheCreationTokens: 20}
	data := billingEventData(cmd, p)
	require.Equal(t, "60", data["input_tokens"])
	require.Equal(t, "20", data["cache_read_tokens"])
	require.Equal(t, "20", data["cache_creation_tokens"])
	require.NotContains(t, data, "first_token_ms")
	require.Equal(t, "false", data["long_context_billing_applied"])
	p.Cost.LongContextBillingApplied = true
	require.Equal(t, "true", billingEventData(cmd, p)["long_context_billing_applied"])
	for _, n := range []int{-1, 0, 1200} {
		p.GameplayUsage = &UsageLog{FirstTokenMs: &n}
		data = billingEventData(cmd, p)
		if n < 0 {
			require.NotContains(t, data, "first_token_ms")
		} else {
			require.Equal(t, events.S(n), data["first_token_ms"])
		}
	}
}

func TestCreditSnapshotRequiresSuccessfulBillingResult(t *testing.T) {
	defer events.SetSink(nil)
	p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 0.2}, APIKey: &APIKey{ID: 3}}
	cmd := &UsageBillingCommand{UserID: 2, APIKeyID: 3, RequestID: "shield", BalanceCost: 0.2}
	for _, kind := range []string{"billing.calculated", "billing.completed", "custom.event"} {
		for _, result := range []*UsageBillingApplyResult{nil, {Applied: false}, {Applied: true}} {
			var got events.Event
			events.SetSink(func(e events.Event) { got = e })
			emitBillingEvent(kind, cmd, p, result)
			require.Equal(t, kind, got.Type)
			if result != nil && result.Applied {
				require.Equal(t, "true", got.Data["billing_settled"])
				require.Equal(t, "0.2", got.Data["usage_credit_cost"])
			} else {
				require.Equal(t, "false", got.Data["billing_settled"])
				require.Equal(t, "0", got.Data["usage_credit_cost"])
			}
		}
	}
}

type calculatedEventBillingRepo struct {
	UsageBillingRepository
	applying func()
	result   *UsageBillingApplyResult
	err      error
}

func (r *calculatedEventBillingRepo) Apply(context.Context, *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	r.applying()
	return r.result, r.err
}

func TestCalculatedEventIsPublishedOnlyAfterBillingReturns(t *testing.T) {
	defer events.SetSink(nil)
	for _, failed := range []bool{false, true} {
		emitted := []events.Event{}
		events.SetSink(func(e events.Event) { emitted = append(emitted, e) })
		repo := &calculatedEventBillingRepo{result: &UsageBillingApplyResult{Applied: true}, applying: func() { require.Empty(t, emitted) }}
		if failed {
			repo.err = errors.New("billing failed")
		}
		p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 0.2}, User: &User{ID: 2}, APIKey: &APIKey{ID: 3}, Account: &Account{ID: 1}, SimpleModeKeyRateLimitOnly: true}
		_, err := applyUsageBilling(context.Background(), "shield", nil, p, &billingDeps{deferredService: &DeferredService{}}, repo)
		if failed {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
		require.NotEmpty(t, emitted)
		require.Equal(t, "billing.calculated", emitted[0].Type)
		require.Equal(t, events.S(!failed), emitted[0].Data["billing_settled"])
	}
}
