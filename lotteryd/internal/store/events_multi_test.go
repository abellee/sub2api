package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/api/events"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestMultiEventActionsShareLimitsButKeepIndependentReceiptsAndFailures(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	gift, err := st.UpsertItem("multi-gift", "Gift", "", "", "{}")
	require.NoError(t, err)
	effect, err := st.UpsertItem("multi-effect", "Effect", "", "grant_points", `{"points":100}`)
	require.NoError(t, err)
	r := gameplayRule("multiple", 1)
	r.EventTypes = []string{"announcement.read", "user.logged_in"}
	r.UserLimit, r.DailyLimit, r.TotalLimit, r.CooldownSeconds = 1, 1, 1, 3600
	r.Actions = []store.EventRuleAction{
		{EventAction: store.EventAction{Kind: "item_effect", ItemID: effect, Quantity: 1, ConsumeItem: true}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "grant_points", Points: 5}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "grant_points", Points: 7}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "grant_points", Points: 99}, Probability: 0},
		{EventAction: store.EventAction{Kind: "grant_item", ItemID: gift, Quantity: 2}, Probability: 1000000},
	}
	saveGameplayRule(t, st, r)
	e := gameplayEvent("multi-first")
	receiveGameplayEvent(t, st, e)
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 12)
	require.EqualValues(t, 2, gameplayInventory(t, st, gift))
	e = gameplayEvent("multi-secondary")
	e.Type = "user.logged_in"
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 12)
	for status, count := range map[string]int64{"applied": 3, "failed": 1, "missed": 2, "limited": 4} {
		page, err := st.EventLogs(ctx, "", status, 1, 20, true)
		require.NoError(t, err)
		require.Equal(t, count, page.Total, status)
	}
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	require.Len(t, rules, 1)
	require.EqualValues(t, 1, rules[0].TotalTriggered)
	require.Equal(t, r.EventTypes, rules[0].EventTypes)
	require.Len(t, rules[0].Actions, 5)
	tx, err := st.Begin()
	require.NoError(t, err)
	var references int
	require.NoError(t, tx.QueryRow(`SELECT COUNT(DISTINCT ref_id) FROM points_transactions WHERE source='event_reward'`).Scan(&references))
	require.Equal(t, 2, references)
	require.NoError(t, tx.Rollback())
}

func TestMultiActionQueuePreservesEachEffectSnapshot(t *testing.T) {
	st := storetest.Open(t)
	id, err := st.UpsertItem("multi-snapshot", "Effect", "", "grant_points", `{"points":11}`)
	require.NoError(t, err)
	r := gameplayRule("snapshot", 1)
	r.Actions = []store.EventRuleAction{
		{EventAction: store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "grant_points", Points: 3}, Probability: 1000000},
	}
	r = saveGameplayRule(t, st, r)
	receiveGameplayEvent(t, st, gameplayEvent("multi-snapshot"))
	_, err = st.UpsertItem("multi-snapshot", "Effect", "", "grant_points", `{"points":999}`)
	require.NoError(t, err)
	r.Actions[1].Points = 100
	r.Actions[0].Probability = 0
	saveGameplayRule(t, st, r)
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 14)
	wantGameplayLogCount(t, st, "applied", 2)
}

func TestMultiActionCreditRanksEachItemAndSettlesOnlyItsOwnReceipt(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	small := creditRule(t, st, "multi-small", "0.1", 100)
	large := creditRule(t, st, "multi-large", "1", 100)
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	for _, r := range rules {
		require.NoError(t, st.DisableEventRule(ctx, r.ID))
	}
	r := gameplayRule("credit-actions", 1)
	r.EventType = "billing.completed"
	r.Actions = []store.EventRuleAction{
		{EventAction: store.EventAction{Kind: "item_effect", ItemID: small, Quantity: 1, ConsumeItem: true}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "item_effect", ItemID: large, Quantity: 1, ConsumeItem: true}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "grant_points", Points: 7}, Probability: 1000000},
	}
	r = saveGameplayRule(t, st, r)
	creditEvent(t, st, "multi-credit", "multi-credit", "0.2")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, large, job.ItemID)
	require.Equal(t, "0.20000000", job.Amount)
	for _, status := range []string{"pending", "skipped"} {
		page, err := st.EventLogs(ctx, "billing.completed", status, 1, 20, true)
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total, status)
	}
	wantGameplayPoints(t, st, 7)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	page, err := st.EventLogs(ctx, "billing.completed", "", 1, 20, true)
	require.NoError(t, err)
	require.Len(t, page.Items, 3)
	for _, row := range page.Items {
		switch row["action_index"].(float64) {
		case 0:
			require.Equal(t, "skipped", row["status"])
			require.Equal(t, "0", row["amount"])
		case 1:
			require.Equal(t, "applied", row["status"])
			require.Equal(t, "0.20000000", row["amount"])
		case 2:
			require.Equal(t, "applied", row["status"])
			require.Equal(t, "7", row["amount"])
		}
	}
	r.Actions[1].Probability = 0
	saveGameplayRule(t, st, r)
	creditEvent(t, st, "multi-credit-fallback", "multi-credit-fallback", "0.2")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, small, job.ItemID)
	require.Equal(t, "0.10000000", job.Amount)
}

func TestMultiEventSecondaryClockSubscriptionIsActive(t *testing.T) {
	st := storetest.Open(t)
	r := gameplayRule("clock-secondary", 3)
	r.EventTypes = []string{"announcement.read", "user.age_updated"}
	saveGameplayRule(t, st, r)
	require.NoError(t, st.UpsertRegisteredAt(2, "", time.Now().Add(-48*time.Hour)))
	d := events.NewDispatcher("lotteryd", 1, 32, st.ReceiveEvent)
	events.SetSink(d.Submit)
	defer func() { events.SetSink(nil); d.Stop() }()
	require.NoError(t, st.EmitEventClock(context.Background(), time.Now()))
	deadline := time.Now().Add(2 * time.Second)
	for d.Sent.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	require.Positive(t, d.Sent.Load())
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 3)
}
