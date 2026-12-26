package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestMonitorUserCounts(t *testing.T) {
	ctx := t.Context()
	c, advance := newAdaptiveCache(t, 5, 10)
	ok, err := c.IncrementWaitCount(ctx, 100, 2)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = c.AcquireUserSlot(ctx, 101, 5, "regular")
	require.NoError(t, err)
	require.True(t, ok)
	for _, id := range []int64{101, 102} {
		ok, err = c.AcquireLiveLease(ctx, id, 5, id, 5, id, "lease", service.LiveSlotReplacement{})
		require.NoError(t, err)
		require.True(t, ok)
	}
	check := func(want map[int64]int) {
		t.Helper()
		got, err := c.MonitorUserCounts(ctx)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	check(map[int64]int{101: 2, 102: 1})
	require.NoError(t, c.ReleaseUserSlot(ctx, 101, "regular"))
	check(map[int64]int{101: 1, 102: 1})
	advance(45 * time.Second)
	ok, err = c.RefreshLiveLease(ctx, 102, 102, 102, "lease")
	require.NoError(t, err)
	require.True(t, ok)
	advance(16 * time.Second)
	check(map[int64]int{102: 1})
	require.NoError(t, c.ReleaseLiveLease(ctx, 102, 102, 102, "lease"))
	check(map[int64]int{})
}

func TestMonitorUserIdentities(t *testing.T) {
	r, client := newUserEntRepo(t)
	ctx := t.Context()
	create := func(email, status string) int64 {
		u, err := client.User.Create().SetEmail(email).SetStatus(status).SetNotes("team").SetPasswordHash("test").Save(ctx)
		require.NoError(t, err)
		return u.ID
	}
	active := create("active@example.com", service.StatusActive)
	disabled := create("disabled@example.com", "disabled")
	create("idle@example.com", service.StatusActive)
	users, err := r.MonitorUserIdentities(ctx, []int64{active, disabled})
	require.NoError(t, err)
	require.Equal(t, []service.User{{ID: active, Email: "active@example.com", Notes: "team"}}, users)
}
