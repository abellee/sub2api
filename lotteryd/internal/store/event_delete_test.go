package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store/storetest"
)

func TestDeleteEventRuleKeepsHistoryAndStopsQueuedRewards(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	rule := saveGameplayRule(t, st, gameplayRule("delete me", 7))
	receiveGameplayEvent(t, st, gameplayEvent("already-awarded"))
	drainGameplayEvents(t, st)
	receiveGameplayEvent(t, st, gameplayEvent("queued-before-delete"))
	require.NoError(t, st.DeleteEventRule(ctx, rule.ID))
	require.NoError(t, st.DeleteEventRule(ctx, rule.ID))
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	require.Empty(t, rules)
	rule.Enabled = true
	_, err = st.SaveEventRule(ctx, rule)
	require.ErrorIs(t, err, sql.ErrNoRows)
	require.ErrorIs(t, st.DisableEventRule(ctx, rule.ID), sql.ErrNoRows)
	require.ErrorIs(t, st.DeleteEventRule(ctx, rule.ID+1000), sql.ErrNoRows)
	receiveGameplayEvent(t, st, gameplayEvent("after-delete"))
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 7)
	wantGameplayLogCount(t, st, "applied", 1)
	wantGameplayLogCount(t, st, "skipped", 1)
	logs, err := st.EventLogs(ctx, "announcement.read", "applied", 1, 20, true)
	require.NoError(t, err)
	require.Equal(t, "delete me", logs.Items[0]["rule_name"])
}
