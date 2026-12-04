package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/effects"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
	"time"
)

func setDeductionLimit(t *testing.T, st *store.Store, id int64, amount string, duration int64, unit string) {
	t.Helper()
	limit := effects.ItemDeductionLimit{Amount: amount, Duration: duration, Unit: unit}
	require.NoError(t, limit.Validate())
	raw, err := json.Marshal(limit)
	require.NoError(t, err)
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET usage_scope=jsonb_set(usage_scope,'{deduction_limit}',$2::jsonb) WHERE id=$1`, id, raw)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

func setDeductionLimits(t *testing.T, st *store.Store, id int64, limits []effects.ItemDeductionLimit) {
	t.Helper()
	scope := effects.ItemUsageScope{DeductionLimits: limits}
	require.NoError(t, scope.Validate())
	raw, err := json.Marshal(scope)
	require.NoError(t, err)
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET usage_scope=$2 WHERE id=$1`, id, raw)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

func TestFiveAndTwelveHourLimitsApplyTogetherAndReleaseIndependently(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "stacked-windows", "50", 100)
	setDeductionLimits(t, st, id, []effects.ItemDeductionLimit{{Amount: "1", Duration: 5, Unit: "hour"}, {Amount: "2", Duration: 12, Unit: "hour"}})
	reserve := func(request string, want string) {
		creditEvent(t, st, request, request, "20")
		drainGameplayEvents(t, st)
		job, err := st.NextUsageCredit(ctx)
		require.NoError(t, err)
		if want == "" {
			require.Nil(t, job)
			return
		}
		require.NotNil(t, job)
		require.Equal(t, want, job.Amount)
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	}
	reserve("stacked-first", "1.00000000")
	reserve("stacked-short-blocked", "")
	// At hour 5 the first short window has released; the 12-hour window has $1 left.
	setItemSQL(t, st, id, `UPDATE usage_credit_jobs SET created_at=clock_timestamp()-INTERVAL '5 hours 1 minute' WHERE (payload->>'item_id')::bigint=$1`)
	reserve("stacked-second", "1.00000000")
	// At hour 10 both short windows have released, but the longer window still contains $2.
	setItemSQL(t, st, id, `UPDATE usage_credit_jobs SET created_at=clock_timestamp()-CASE WHEN request_id='stacked-first' THEN INTERVAL '10 hours 2 minutes' ELSE INTERVAL '5 hours 1 minute' END WHERE (payload->>'item_id')::bigint=$1`)
	reserve("stacked-long-blocked", "")
	// At hour 12 the oldest $1 leaves the long window, enabling another deduction.
	setItemSQL(t, st, id, `UPDATE usage_credit_jobs SET created_at=clock_timestamp()-CASE WHEN request_id='stacked-first' THEN INTERVAL '12 hours 2 minutes' ELSE INTERVAL '7 hours 1 minute' END WHERE (payload->>'item_id')::bigint=$1`)
	reserve("stacked-resumed", "1.00000000")
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, "47.00000000", *page.Items[0].RemainingCredit)
	require.Len(t, page.Items[0].UsageScope.DeductionLimits, 2)
}

func TestRollingDeductionLimitClipsCountsPendingRetriesAndRestoresAfterLookback(t *testing.T) {
	for _, unit := range []string{"hour", "day"} {
		t.Run(unit, func(t *testing.T) {
			st := storetest.Open(t)
			ctx := context.Background()
			id := creditRule(t, st, "rolling-credit", "1", 100)
			setDeductionLimit(t, st, id, "0.3", 2, unit)
			creditEvent(t, st, "window-first", "window-first", "0.2")
			drainGameplayEvents(t, st)
			first, err := st.NextUsageCredit(ctx)
			require.NoError(t, err)
			require.NotNil(t, first)
			require.Equal(t, "0.20000000", first.Amount)
			require.NoError(t, st.FinishUsageCredit(ctx, first.EffectID, errors.New("retry later")))
			// Keep the pending retry out of this test's job reads; it must still occupy quota.
			tx, err := st.Begin()
			require.NoError(t, err)
			_, err = tx.Exec(`UPDATE usage_credit_jobs SET available_at=NOW()+INTERVAL '1 day' WHERE effect_id=$1`, first.EffectID)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
			creditEvent(t, st, "window-second", "window-second", "0.2")
			drainGameplayEvents(t, st)
			second, err := st.NextUsageCredit(ctx)
			require.NoError(t, err)
			require.NotNil(t, second)
			require.Equal(t, "0.10000000", second.Amount)
			require.NoError(t, st.FinishUsageCredit(ctx, second.EffectID, nil))
			// Retrying another event for the same charge cannot reserve more.
			creditEvent(t, st, "window-duplicate", "window-second", "0.2")
			drainGameplayEvents(t, st)
			e := gameplayEvent("window-blocked-old-event")
			e.Type = "billing.completed"
			e.OccurredAt = time.Now().Add(-30 * 24 * time.Hour)
			e.Data = map[string]string{"api_key_id": "3", "source_id": e.ID, "actual_cost": "0.2", "usage_credit_cost": "0.2", "billing_settled": "true"}
			receiveGameplayEvent(t, st, e)
			drainGameplayEvents(t, st)
			job, err := st.NextUsageCredit(ctx)
			require.NoError(t, err)
			require.Nil(t, job)
			logs, err := st.EventLogs(ctx, "billing.completed", "limited", 1, 20, true)
			require.NoError(t, err)
			require.EqualValues(t, 1, logs.Total)
			page, err := st.Inventory(ctx, 2, 1, 20)
			require.NoError(t, err)
			require.Equal(t, "0.70000000", *page.Items[0].RemainingCredit)
			// The same 36-hour-old deduction remains inside 2 days, but outside 2 hours.
			tx, err = st.Begin()
			require.NoError(t, err)
			_, err = tx.Exec(`UPDATE usage_credit_jobs SET created_at=clock_timestamp()-INTERVAL '36 hours' WHERE (payload->>'item_id')::bigint=$1`, id)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
			creditEvent(t, st, "window-36-hours", "window-36-hours", "0.2")
			drainGameplayEvents(t, st)
			job, err = st.NextUsageCredit(ctx)
			require.NoError(t, err)
			if unit == "hour" {
				require.NotNil(t, job)
				require.Equal(t, "0.20000000", job.Amount)
				require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
			} else {
				require.Nil(t, job)
			}
			if unit == "day" {
				tx, err = st.Begin()
				require.NoError(t, err)
				_, err = tx.Exec(`UPDATE usage_credit_jobs SET created_at=clock_timestamp()-INTERVAL '49 hours' WHERE (payload->>'item_id')::bigint=$1`, id)
				require.NoError(t, err)
				require.NoError(t, tx.Commit())
				creditEvent(t, st, "window-restored", "window-restored", "0.2")
				drainGameplayEvents(t, st)
				job, err = st.NextUsageCredit(ctx)
				require.NoError(t, err)
				require.NotNil(t, job)
				require.Equal(t, "0.20000000", job.Amount)
			}
		})
	}
}

func TestDeductionLimitSharedByCopiesForPassiveAndActiveItems(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprint(active), func(t *testing.T) {
			st := storetest.Open(t)
			ctx := context.Background()
			id := creditRule(t, st, "shared-limit", "0.1", 100)
			require.NoError(t, st.AddUserItems(2, id, 2))
			setDeductionLimit(t, st, id, "0.25", 1, "day")
			if active {
				setItemSQL(t, st, id, `UPDATE items SET use_mode='active' WHERE id=$1`)
			}
			for i, amount := range []string{"0.10000000", "0.10000000", "0.05000000"} {
				if active {
					_, err := st.ActivateInventory(ctx, 2, store.InventoryActivation{RequestID: fmt.Sprintf("12345678-1234-1234-1234-%012d", i), ItemID: id})
					require.NoError(t, err)
				}
				creditEvent(t, st, fmt.Sprint(i), fmt.Sprint(i), "1")
				drainGameplayEvents(t, st)
				job, err := st.NextUsageCredit(ctx)
				require.NoError(t, err)
				require.NotNil(t, job)
				require.Equal(t, amount, job.Amount)
				require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
			}
			require.NoError(t, st.AddUserItems(2, id, 1))
			creditEvent(t, st, "extra-copy", "extra-copy", "1")
			drainGameplayEvents(t, st)
			job, err := st.NextUsageCredit(ctx)
			require.NoError(t, err)
			require.Nil(t, job)
			page, err := st.Inventory(ctx, 2, 1, 20)
			require.NoError(t, err)
			for _, it := range page.Items {
				if !it.Expired {
					require.Equal(t, 2, it.Quantity)
					require.Equal(t, "0.05000000", *it.RemainingCredit)
					require.Equal(t, active, it.Using)
				}
			}
			fallback := creditRule(t, st, "window-fallback", "0.02", 100)
			creditEvent(t, st, "fallback", "fallback", "1")
			drainGameplayEvents(t, st)
			job, err = st.NextUsageCredit(ctx)
			require.NoError(t, err)
			require.NotNil(t, job)
			require.Equal(t, fallback, job.ItemID)
		})
	}
}

func TestConcurrentDeductionReservationsStayWithinWindowLimit(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "concurrent-window", "1", 100)
	setDeductionLimits(t, st, id, []effects.ItemDeductionLimit{{Amount: "0.2", Duration: 1, Unit: "hour"}, {Amount: "0.10000001", Duration: 1, Unit: "day"}})
	for i := range 20 {
		creditEvent(t, st, fmt.Sprintf("window-%d", i), fmt.Sprintf("window-%d", i), "0.02")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				worked, err := st.ProcessNextEvent(ctx)
				if err != nil {
					errs <- err
					return
				}
				if !worked {
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var sum int64
	for {
		job, err := st.NextUsageCredit(ctx)
		require.NoError(t, err)
		if job == nil {
			break
		}
		n, err := effects.Units(job.Amount)
		require.NoError(t, err)
		sum += n
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	}
	require.EqualValues(t, 10000001, sum)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, "0.89999999", *page.Items[0].RemainingCredit)
}

func TestWindowLimitPreservesRandomRulesAndConsumesOneTotalAcrossWindows(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "total-across-windows", "50", 50)
	setDeductionLimit(t, st, id, "5", 1, "hour")
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	rule := rules[0]
	rule.Probability = 0
	_, err = st.SaveEventRule(ctx, rule)
	require.NoError(t, err)
	creditEvent(t, st, "window-missed", "window-missed", "20")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	require.EqualValues(t, 1, gameplayInventory(t, st, id))
	rule.Probability = 1000000
	_, err = st.SaveEventRule(ctx, rule)
	require.NoError(t, err)
	for i := range 10 {
		// The original 50% minimum yields at least $5; apply the $5 window cap afterward.
		request := fmt.Sprintf("total-window-%d", i)
		creditEvent(t, st, request, request, "20")
		drainGameplayEvents(t, st)
		job, err = st.NextUsageCredit(ctx)
		require.NoError(t, err)
		require.NotNil(t, job)
		require.Equal(t, "5.00000000", job.Amount)
		require.Equal(t, effects.Money(int64(45-5*i)*100000000), job.RemainingCredit)
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
		if i < 9 {
			require.EqualValues(t, 1, gameplayInventory(t, st, id))
		}
		blocked := request + "-blocked"
		creditEvent(t, st, blocked, blocked, "20")
		drainGameplayEvents(t, st)
		job, err = st.NextUsageCredit(ctx)
		require.NoError(t, err)
		require.Nil(t, job)
		// Move only the window history; the item's remaining total must persist.
		setItemSQL(t, st, id, `UPDATE usage_credit_jobs SET created_at=clock_timestamp()-INTERVAL '2 hours' WHERE (payload->>'item_id')::bigint=$1`)
	}
	require.Zero(t, gameplayInventory(t, st, id))
	creditEvent(t, st, "total-exhausted", "total-exhausted", "20")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
}
