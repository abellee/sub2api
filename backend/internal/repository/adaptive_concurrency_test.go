package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type rangeSettings struct {
	service.SettingRepository
	raw string
}

func (r *rangeSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{service.SettingKeyAdaptiveConcurrency: r.raw}, nil
}

func newAdaptiveCache(t *testing.T, minimum, maximum int) (*concurrencyCache, func(time.Duration)) {
	t.Helper()
	return adaptiveCacheFromJSON(t, fmt.Sprintf(`{"min":%d,"max":%d}`, minimum, maximum))
}

func adaptiveCacheFromJSON(t *testing.T, raw string) (*concurrencyCache, func(time.Duration)) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	now := time.Unix(1800000000, 0)
	server.SetTime(now)
	c := NewConcurrencyCache(client, 15, 900).(*concurrencyCache)
	c.settings = service.NewSettingService(&rangeSettings{raw: raw}, nil)
	guard := service.NewCostGuardService(c.settings)
	require.NoError(t, guard.Start(t.Context()))
	t.Cleanup(guard.Stop)
	return c, func(d time.Duration) {
		now = now.Add(d)
		server.FastForward(d)
		server.SetTime(now)
	}
}

func TestAdaptiveConcurrencyRapidDropAndReset(t *testing.T) {
	c, advance := newAdaptiveCache(t, 50, 600)
	ctx := t.Context()
	s := service.NewConcurrencyService(c)
	user := &service.User{ID: 2, Concurrency: 3}
	limit := func(want int) {
		t.Helper()
		view := s.UserWithCurrentLimit(ctx, user)
		require.Equal(t, 3, user.Concurrency)
		require.Equal(t, &service.ConcurrencyRange{Min: 50, Max: 600}, view.AdaptiveConcurrency)
		require.Equal(t, want, view.Concurrency)
	}
	limit(50)
	now, err := c.rdb.Time(ctx).Result()
	require.NoError(t, err)
	var slots []redis.Z
	for i := 1; i <= 499; i++ {
		slots = append(slots, redis.Z{Score: float64(now.Unix()), Member: fmt.Sprintf("r%03d", i)})
	}
	require.NoError(t, c.rdb.ZAdd(ctx, userSlotKey(2), slots...).Err())
	got, err := s.AcquireUserSlot(ctx, 2, 3)
	require.NoError(t, err)
	require.True(t, got.Acquired)
	limit(550)
	// The peak stays real even when the same requests were held for over 30s.
	advance(time.Minute)
	got.ReleaseFunc()
	require.NoError(t, c.rdb.ZRemRangeByRank(ctx, userSlotKey(2), 0, 480).Err())
	limit(550)
	advance(29 * time.Second)
	loads, err := c.GetUsersLoadBatch(ctx, []service.UserWithConcurrency{{ID: 2}, {ID: 3}})
	require.NoError(t, err)
	require.Equal(t, 18, loads[2].CurrentConcurrency)
	require.Equal(t, 550, loads[2].AdaptiveLimit)
	require.Equal(t, 50, loads[3].AdaptiveLimit)
	advance(time.Second)
	limit(68)
	advance(569 * time.Second)
	low, err := s.AcquireUserSlot(ctx, 2, 3)
	require.NoError(t, err)
	require.True(t, low.Acquired)
	low.ReleaseFunc()
	limit(69)
	advance(time.Second)
	limit(50)
	c.settings = nil
	require.Same(t, user, s.UserWithCurrentLimit(ctx, user))
	denied, err := s.AcquireUserSlot(ctx, 2, 3)
	require.NoError(t, err)
	require.False(t, denied.Acquired)
}

func TestAdaptiveConcurrencyWindowMaxAndLive(t *testing.T) {
	c, advance := newAdaptiveCache(t, 10, 60)
	ctx := t.Context()
	s := service.NewConcurrencyService(c)
	var releases []func()
	limit := func(want int) {
		t.Helper()
		require.Equal(t, want, s.UserWithCurrentLimit(ctx, &service.User{ID: 2}).Concurrency)
	}
	take := func() {
		t.Helper()
		result, err := s.AcquireUserSlot(ctx, 2, 0)
		require.NoError(t, err)
		require.True(t, result.Acquired)
		releases = append(releases, result.ReleaseFunc)
	}
	for range 5 {
		take()
	}
	limit(55)
	for range 5 {
		take()
	}
	limit(60)
	for _, release := range releases {
		release()
	}
	advance(15 * time.Second)
	releases = nil
	for range 6 {
		take()
	}
	for _, release := range releases {
		release()
	}
	limit(60)
	advance(15 * time.Second)
	limit(56)
	advance(15 * time.Second)
	limit(50)
	advance(570 * time.Second)
	limit(10)
	reserved, err := c.AcquireAccountSlot(ctx, 11, 1, "setup")
	require.NoError(t, err)
	require.True(t, reserved)
	live, err := c.AcquireLiveLease(ctx, 11, 1, 2, 1, 5, "call", service.LiveSlotReplacement{Account: true})
	require.NoError(t, err)
	require.True(t, live)
	require.NoError(t, c.ReleaseAccountSlot(ctx, 11, "setup"))
	count, err := c.GetUserConcurrency(ctx, 2)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	releases = nil
	for range 59 {
		take()
	}
	full, err := s.AcquireUserSlot(ctx, 2, 0)
	require.NoError(t, err)
	require.False(t, full.Acquired)
	live, err = c.AcquireLiveLease(ctx, 12, 1, 2, 1000, 5, "blocked", service.LiveSlotReplacement{Account: true})
	require.NoError(t, err)
	require.False(t, live)
	// Independent account limits still apply.
	ok, err := c.AcquireAccountSlot(ctx, 11, 1, "blocked")
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, c.ReleaseLiveLease(ctx, 11, 2, 5, "call"))
	take()
	limit(60)
}

func TestAdaptiveConcurrencyThresholdRestartsTenMinutes(t *testing.T) {
	c, advance := newAdaptiveCache(t, 20, 100)
	ctx := t.Context()
	s := service.NewConcurrencyService(c)
	for i := 0; i < 15; i++ {
		ok, err := c.AcquireUserSlot(ctx, 2, 1, fmt.Sprint(i))
		require.NoError(t, err)
		require.True(t, ok)
	}
	require.NoError(t, c.ReleaseUserSlot(ctx, 2, "14"))
	advance(599 * time.Second)
	ok, err := c.AcquireUserSlot(ctx, 2, 1, "again")
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, c.ReleaseUserSlot(ctx, 2, "again"))
	advance(31 * time.Second)
	view := s.UserWithCurrentLimit(ctx, &service.User{ID: 2})
	require.Equal(t, 64, view.Concurrency)
	advance(569 * time.Second)
	view = s.UserWithCurrentLimit(ctx, &service.User{ID: 2})
	require.Equal(t, 20, view.Concurrency)
}

func TestAdaptiveConcurrencyConcurrentAdmission(t *testing.T) {
	c, _ := newAdaptiveCache(t, 5, 12)
	ctx := t.Context()
	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 40)
	for i := range 40 {
		go func() {
			ok, err := c.AcquireUserSlot(ctx, 2, 200, fmt.Sprint(i))
			done <- result{ok, err}
		}()
	}
	accepted := 0
	for range 40 {
		r := <-done
		require.NoError(t, r.err)
		if r.ok {
			accepted++
		}
	}
	require.Equal(t, 12, accepted)
	loads, err := c.GetUsersLoadBatch(ctx, []service.UserWithConcurrency{{ID: 2}})
	require.NoError(t, err)
	require.Equal(t, 12, loads[2].AdaptiveLimit)
	require.Equal(t, 100, loads[2].LoadRate)
}

func TestAdaptiveConcurrencyLowTrafficAcrossGateways(t *testing.T) {
	first, advance := newAdaptiveCache(t, 50, 600)
	second := NewConcurrencyCache(first.rdb, 15, 900).(*concurrencyCache)
	second.settings = first.settings
	ctx := t.Context()
	s := service.NewConcurrencyService(second)
	user := &service.User{ID: 2, Concurrency: 3}
	for i := range 18 {
		ok, err := first.AcquireUserSlot(ctx, 2, 3, fmt.Sprint(i))
		require.NoError(t, err)
		require.True(t, ok)
	}
	require.Equal(t, 68, s.UserWithCurrentLimit(ctx, user).Concurrency)
	advance(599 * time.Second)
	require.NoError(t, second.ReleaseUserSlot(ctx, 2, "0"))
	require.Equal(t, 68, s.UserWithCurrentLimit(ctx, user).Concurrency)
	advance(time.Second)
	require.Equal(t, 50, s.UserWithCurrentLimit(ctx, user).Concurrency)
	slot, err := s.AcquireUserSlot(ctx, 2, 3)
	require.NoError(t, err)
	require.True(t, slot.Acquired)
	require.Equal(t, 50, s.UserWithCurrentLimit(ctx, user).Concurrency)
	slot.ReleaseFunc()
}

func TestAdaptiveConcurrencyPerUserFastWindow(t *testing.T) {
	c, advance := newAdaptiveCache(t, 50, 600)
	peer := NewConcurrencyCache(c.rdb, 15, 900).(*concurrencyCache)
	peer.settings = c.settings
	ctx := t.Context()
	take := func(id int64, start, n int) {
		t.Helper()
		for i := range n {
			ok, err := c.AcquireUserSlot(ctx, id, 1, fmt.Sprint(start+i))
			require.NoError(t, err)
			require.True(t, ok)
		}
	}
	check := func(window, limit int) {
		t.Helper()
		loads, err := peer.GetUsersLoadBatch(ctx, []service.UserWithConcurrency{{ID: 2}, {ID: 3}})
		require.NoError(t, err)
		require.Equal(t, window, loads[2].AdaptiveWindowSeconds)
		require.Equal(t, limit, loads[2].AdaptiveLimit)
		require.Equal(t, 30, loads[3].AdaptiveWindowSeconds)
	}
	take(2, 0, 9)
	take(3, 0, 9)
	check(30, 59)
	advance(4 * time.Second)
	// The tenth concurrent request is Live and arrives through a second gateway.
	ok, err := peer.AcquireLiveLease(ctx, 11, 1, 2, 1, 5, "live", service.LiveSlotReplacement{})
	require.NoError(t, err)
	require.True(t, ok)
	check(5, 60)
	advance(4 * time.Second)
	take(2, 9, 10)
	check(5, 70)
	advance(4 * time.Second)
	// Turnover does not extend fast mode if simultaneous use stays flat.
	for range 20 {
		require.NoError(t, c.ReleaseUserSlot(ctx, 2, "0"))
		take(2, 0, 1)
	}
	check(5, 70)
	advance(time.Second)
	check(30, 70)
}

func TestAdaptiveConcurrencyCustomWindowsAndPeakExpiry(t *testing.T) {
	c, advance := adaptiveCacheFromJSON(t, `{"min":10,"max":600,"window_seconds":12,"fast_window_seconds":3,"growth_threshold":4}`)
	ctx := t.Context()
	take := func(start, n int) {
		t.Helper()
		for i := range n {
			ok, err := c.AcquireUserSlot(ctx, 2, 1, fmt.Sprint(start+i))
			require.NoError(t, err)
			require.True(t, ok)
		}
	}
	check := func(window, limit int) {
		t.Helper()
		loads, err := c.GetUsersLoadBatch(ctx, []service.UserWithConcurrency{{ID: 2}})
		require.NoError(t, err)
		require.Equal(t, window, loads[2].AdaptiveWindowSeconds)
		require.Equal(t, limit, loads[2].AdaptiveLimit)
	}
	take(0, 25)
	check(3, 75)
	for i := range 25 {
		require.NoError(t, c.ReleaseUserSlot(ctx, 2, fmt.Sprint(i)))
	}
	advance(3 * time.Second)
	take(0, 3)
	check(12, 75)
	advance(3 * time.Second)
	// Previous three admissions are outside the growth window.
	take(3, 1)
	check(12, 75)
	take(4, 3)
	check(3, 57)
	advance(3 * time.Second)
	check(12, 57)
	for i := range 7 {
		require.NoError(t, c.ReleaseUserSlot(ctx, 2, fmt.Sprint(i)))
	}
	advance(11 * time.Second)
	check(12, 57)
	advance(time.Second)
	check(12, 50)
}

func TestAdaptiveConcurrencyForecastUsesRecentSpeed(t *testing.T) {
	c, advance := newAdaptiveCache(t, 50, 1500)
	peer := NewConcurrencyCache(c.rdb, 15, 900).(*concurrencyCache)
	peer.settings = c.settings
	ctx := t.Context()
	take := func(id int64, start, n int) {
		t.Helper()
		for i := range n {
			ok, err := c.AcquireUserSlot(ctx, id, 1, fmt.Sprint(start+i))
			require.NoError(t, err)
			require.True(t, ok)
		}
	}
	check := func(id int64, current, limit, window int) {
		t.Helper()
		loads, err := peer.GetUsersLoadBatch(ctx, []service.UserWithConcurrency{{ID: id}})
		require.NoError(t, err)
		require.Equal(t, current, loads[id].CurrentConcurrency)
		require.Equal(t, window, loads[id].AdaptiveWindowSeconds)
		require.Equal(t, limit, loads[id].AdaptiveLimit)
	}
	// All three users gain 100 over five seconds. Only the timing differs.
	for second := range 5 {
		if second != 0 {
			advance(time.Second)
		}
		take(2, second*20, 20)
		if second == 0 {
			take(3, 0, 90)
		}
	}
	take(3, 90, 10)
	take(4, 0, 99)
	ok, err := peer.AcquireLiveLease(ctx, 11, 1, 4, 1, 5, "call", service.LiveSlotReplacement{})
	require.NoError(t, err)
	require.True(t, ok)
	check(2, 100, 250, 5) // steady, +60 in the last 3 seconds
	check(3, 100, 167, 5) // slowing, +10
	check(4, 100, 317, 5) // sudden, +100
	// The next 200 arrive immediately. The forecast cannot exceed 500.
	take(4, 100, 200)
	check(4, 300, 800, 5)
	advance(3 * time.Second)
	check(4, 300, 450, 5)
	advance(2 * time.Second)
	check(4, 300, 350, 30)
	// No double counting when a Live call is replaced with a regular request.
	require.NoError(t, peer.ReleaseLiveLease(ctx, 11, 4, 5, "call"))
	take(4, 300, 1)
	check(4, 300, 350, 30)
}

func TestAdaptiveConcurrencyNormalForecastAndBounds(t *testing.T) {
	c, advance := adaptiveCacheFromJSON(t, `{"min":10,"max":180,"window_seconds":20,"fast_window_seconds":4,"growth_threshold":200,"min_increment":15,"max_increment":75}`)
	ctx := t.Context()
	s := service.NewConcurrencyService(c)
	user := &service.User{ID: 2, Concurrency: 2}
	check := func(want int) {
		t.Helper()
		require.Equal(t, want, s.UserWithCurrentLimit(ctx, user).Concurrency)
	}
	take := func(start, n int) {
		t.Helper()
		for i := range n {
			ok, err := c.AcquireUserSlot(ctx, 2, 2, fmt.Sprint(start+i))
			require.NoError(t, err)
			require.True(t, ok)
		}
	}
	take(0, 2)
	check(17) // minimum increment
	take(2, 18)
	check(70) // +20 over 20s, +20 over 10s
	advance(10 * time.Second)
	check(35) // growth stopped
	take(20, 20)
	check(100) // +40 over 20s, +20 over 10s
	take(40, 40)
	check(155) // maximum increment
	take(80, 30)
	check(180) // global maximum
	advance(time.Second)
	for i := range 100 {
		require.NoError(t, c.ReleaseUserSlot(ctx, 2, fmt.Sprint(i)))
	}
	check(125) // peak 110, shrinking traffic needs only the minimum increment
	advance(20 * time.Second)
	check(25)
}
