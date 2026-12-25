package repository

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newInflightTestEnv(t *testing.T, enabled bool, ttlSeconds int) (*miniredis.Miniredis, *billingCache, *service.BillingCacheService) {
	t.Helper()
	mr := miniredis.RunT(t)
	cache, svc := newInflightTestClient(t, mr, enabled, ttlSeconds)
	return mr, cache, svc
}

func newInflightTestClient(t *testing.T, mr *miniredis.Miniredis, enabled bool, ttlSeconds int) (*billingCache, *service.BillingCacheService) {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cache := &billingCache{rdb: rdb}
	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{
		Enabled:          enabled,
		TTLSeconds:       ttlSeconds,
		DefaultMaxTokens: 8192,
	}
	svc := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(svc.Stop)
	return cache, svc
}

func inflightCount(t *testing.T, cache *billingCache, userID int64) int64 {
	t.Helper()
	zkey, _ := billingInflightKeys(userID)
	n, err := cache.rdb.ZCard(context.Background(), zkey).Result()
	require.NoError(t, err)
	return n
}

func TestInflightReservation_ShortRequestDoesNotExpireAsyncHold(t *testing.T) {
	_, cache, _ := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	allowed, _, err := cache.ReserveInflightBalance(ctx, 2, "long", 1, 10, time.Minute)
	require.NoError(t, err)
	require.True(t, allowed)
	alive, err := cache.RenewInflightBalance(ctx, 2, "long", 24*time.Hour)
	require.NoError(t, err)
	require.True(t, alive)
	allowed, _, err = cache.ReserveInflightBalance(ctx, 2, "short", 1, 10, time.Minute)
	require.NoError(t, err)
	require.True(t, allowed)
	zkey, hkey := billingInflightKeys(2)
	for _, key := range []string{zkey, hkey} {
		ttl, err := cache.rdb.PTTL(ctx, key).Result()
		require.NoError(t, err)
		require.Greater(t, ttl, 23*time.Hour)
	}
}

func TestInflightReservation_ConcurrentAdmitsOnlyWhatBalanceCovers(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 42}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 10.0))

	const n = 20
	var admitted, rejected atomic.Int32
	releases := make(chan func(), n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			release, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 3)
			if err != nil {
				if !errors.Is(err, service.ErrInsufficientBalance) {
					t.Errorf("unexpected error: %v", err)
				}
				rejected.Add(1)
				return
			}
			admitted.Add(1)
			releases <- release
		}()
	}
	close(start)
	wg.Wait()
	close(releases)

	// Balance 10 covers three reservations of 3.
	require.Equal(t, int32(3), admitted.Load())
	require.Equal(t, int32(n-3), rejected.Load())
	require.Equal(t, int64(3), inflightCount(t, cache, user.ID))

	for release := range releases {
		release()
		release() // idempotent
	}
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))

	// After release, capacity is available again.
	release, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 3)
	require.NoError(t, err)
	release()
}

func TestInflightReservation_FirstRequestAlwaysAdmitted(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 7}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 0.01))

	release, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 5)
	require.NoError(t, err, "a lone request keeps legacy behavior even if estimate exceeds balance")
	_, err = svc.ReserveInflightBalance(ctx, user, nil, nil, 0.001)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	release()
	release2, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 0.001)
	require.NoError(t, err)
	release2()
}

func TestInflightReservation_TTLExpiryFreesLeakedReservation(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 1)
	ctx := context.Background()
	user := &service.User{ID: 9}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 1.0))

	_, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 0.8) // leaked: never released
	require.NoError(t, err)
	_, err = svc.ReserveInflightBalance(ctx, user, nil, nil, 0.8)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)

	time.Sleep(1100 * time.Millisecond)
	release, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 0.8)
	require.NoError(t, err)
	require.Equal(t, int64(1), inflightCount(t, cache, user.ID))
	release()
}

func TestInflightReservation_DisabledKeepsLegacyBehavior(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, false, 60)
	ctx := context.Background()
	user := &service.User{ID: 11}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 0.01))
	require.False(t, svc.InflightReservationEnabled())
	for i := 0; i < 5; i++ {
		_, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 10)
		require.NoError(t, err)
	}
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))
}

func TestInflightReservation_SubscriptionUnaffected(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 12}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 0))
	group := &service.Group{ID: 1, SubscriptionType: service.SubscriptionTypeSubscription}
	sub := &service.UserSubscription{ID: 1}
	for i := 0; i < 5; i++ {
		_, err := svc.ReserveInflightBalance(ctx, user, group, sub, 10)
		require.NoError(t, err)
	}
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))
}

func TestInflightReservation_ZeroEstimateSkips(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 13}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 1))
	_, err := svc.ReserveInflightBalance(ctx, user, nil, nil, 0)
	require.NoError(t, err)
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))
}

// downReserveCache 余额读取正常，但预留走一个已关闭的 Redis。
type downReserveCache struct {
	service.BillingCache
	down *billingCache
}

func (d *downReserveCache) ReserveInflightBalance(ctx context.Context, userID int64, requestID string, amount, balance float64, ttl time.Duration) (bool, float64, error) {
	return d.down.ReserveInflightBalance(ctx, userID, requestID, amount, balance, ttl)
}

func (d *downReserveCache) ReleaseInflightBalance(ctx context.Context, userID int64, requestID string) error {
	return d.down.ReleaseInflightBalance(ctx, userID, requestID)
}

func TestInflightReservation_RedisDownFailsOpen(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	up := &billingCache{rdb: rdb}
	require.NoError(t, up.SetUserBalance(context.Background(), 5, 0.01))

	downMR := miniredis.RunT(t)
	downRDB := redis.NewClient(&redis.Options{Addr: downMR.Addr(), MaxRetries: -1, DialTimeout: 100 * time.Millisecond})
	t.Cleanup(func() { _ = downRDB.Close() })
	downMR.Close()

	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
	svc := service.NewBillingCacheService(&downReserveCache{BillingCache: up, down: &billingCache{rdb: downRDB}}, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(svc.Stop)

	user := &service.User{ID: 5}
	for i := 0; i < 3; i++ {
		release, err := svc.ReserveInflightBalance(context.Background(), user, nil, nil, 100)
		require.NoError(t, err)
		release()
	}
}

func TestInflightReservation_ScriptErrorSurfaces(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	cache := &billingCache{rdb: rdb}
	mr.Close()
	_, _, err := cache.ReserveInflightBalance(context.Background(), 1, "r", 1, 1, time.Second)
	require.Error(t, err)
	require.False(t, errors.Is(err, context.Canceled))
	_ = rdb.Close()
}

// 回归：原实现在 handler 返回时即释放预留，而计费（RecordUsage → 余额缓存扣减）是异步的，
// 窗口内的顺序请求看到「在途=0 且余额未扣」全部放行（余额 $1、5×$0.9 → -4.40）。
// 现在预留由计费任务在余额缓存扣减之后才释放。
func TestInflightReservation_SequentialInBillingWindowAdmitsOnlyWhatBalanceCovers(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 77}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 1.0))

	const cost = 0.9
	var pendingBilling []func()
	admitted := 0
	for i := 0; i < 5; i++ {
		res, err := svc.ReserveInflight(ctx, user, nil, nil, cost)
		if err != nil {
			require.ErrorIs(t, err, service.ErrInsufficientBalance)
			continue
		}
		admitted++
		taskDone := res.Acquire() // handler submits the async billing task
		res.HandlerDone()         // handler returns before billing lands
		pendingBilling = append(pendingBilling, func() {
			require.NoError(t, cache.DeductUserBalance(ctx, user.ID, cost))
			taskDone()
		})
	}
	require.Equal(t, 1, admitted, "requests arriving before billing lands must not be admitted")

	for _, bill := range pendingBilling {
		bill()
	}
	bal, err := cache.GetUserBalance(ctx, user.ID)
	require.NoError(t, err)
	require.InDelta(t, 0.1, bal, 1e-9)
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))
}

func TestInflightReservation_RenewalKeepsStreamingReservationAlive(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 1)
	ctx := context.Background()
	user := &service.User{ID: 78}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 1.0))

	res, err := svc.ReserveInflight(ctx, user, nil, nil, 0.8)
	require.NoError(t, err)
	time.Sleep(2500 * time.Millisecond) // streaming well past the 1s TTL
	_, err = svc.ReserveInflight(ctx, user, nil, nil, 0.8)
	require.ErrorIs(t, err, service.ErrInsufficientBalance, "renewed reservation must still count")
	require.Equal(t, int64(1), inflightCount(t, cache, user.ID))

	res.HandlerDone()
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))

	ok, err := cache.RenewInflightBalance(ctx, user.ID, "missing", time.Second)
	require.NoError(t, err)
	require.False(t, ok, "renew must not resurrect a released reservation")
}

func TestInflightReservation_RenewDoesNotResurrectExpiredMember(t *testing.T) {
	_, cache, _ := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	userID := int64(79)
	zkey, hkey := billingInflightKeys(userID)
	// 已过期但尚未被惰性清理的成员（score 在过去）。
	require.NoError(t, cache.rdb.ZAdd(ctx, zkey, redis.Z{Score: float64(time.Now().UnixMilli() - 1000), Member: "stale"}).Err())
	require.NoError(t, cache.rdb.HSet(ctx, hkey, "stale", "0.5").Err())

	ok, err := cache.RenewInflightBalance(ctx, userID, "stale", time.Minute)
	require.NoError(t, err)
	require.False(t, ok, "renew must not resurrect an expired member")
	require.Equal(t, int64(0), inflightCount(t, cache, userID))
	exists, err := cache.rdb.HExists(ctx, hkey, "stale").Result()
	require.NoError(t, err)
	require.False(t, exists)
}

func TestInflightScopeReservation_ReturnsOthersAndReleases(t *testing.T) {
	mr, cache, _ := newInflightTestEnv(t, true, 60)
	ctx := context.Background()

	others, err := cache.ReserveInflightScope(ctx, "apikey:7", "r1", 3, time.Minute)
	require.NoError(t, err)
	require.Zero(t, others)
	others, err = cache.ReserveInflightScope(ctx, "apikey:7", "r2", 2, time.Minute)
	require.NoError(t, err)
	require.InDelta(t, 3, others, 1e-9, "返回登记前其他在途预留的合计")
	others, err = cache.ReserveInflightScope(ctx, "sub:7", "r3", 5, time.Minute)
	require.NoError(t, err)
	require.Zero(t, others, "不同维度互不影响")

	require.NoError(t, cache.ReleaseInflightScope(ctx, "apikey:7", "r1"))
	require.NoError(t, cache.ReleaseInflightScope(ctx, "apikey:7", "r1"))
	others, err = cache.ReserveInflightScope(ctx, "apikey:7", "r4", 1, time.Minute)
	require.NoError(t, err)
	require.InDelta(t, 2, others, 1e-9)

	mr.FastForward(2 * time.Minute)
	others, err = cache.ReserveInflightScope(ctx, "apikey:7", "r5", 1, time.Minute)
	require.NoError(t, err)
	require.Zero(t, others, "过期预留不再计入")
}

func TestReserveFixedCharge_ConcurrentChargesAdmitOnlyWhatAPIKeyQuotaCovers(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 42}
	apiKey := &service.APIKey{ID: 9, UserID: user.ID, Quota: 1.0}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 100))

	const n = 20
	var admitted atomic.Int32
	reservations := make(chan *service.InflightReservation, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := svc.ReserveFixedCharge(ctx, user, apiKey, nil, nil, 0.3)
			if err != nil {
				if !errors.Is(err, service.ErrAPIKeyQuotaExhausted) {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			admitted.Add(1)
			reservations <- res
		}()
	}
	close(start)
	wg.Wait()
	close(reservations)

	require.Equal(t, int32(3), admitted.Load(), "Key 额度 1.0、每笔 0.3：同时在途的不超过 3 笔")
	for res := range reservations {
		res.Release()
	}
	zkey, _ := billingInflightScopeKeys("apikey:9")
	remaining, err := cache.rdb.ZCard(ctx, zkey).Result()
	require.NoError(t, err)
	require.Zero(t, remaining)
	require.Equal(t, int64(0), inflightCount(t, cache, user.ID))
}

func TestInflightReservation_LowBalanceConcurrentAcrossGateways(t *testing.T) {
	mr, cache, svc := newInflightTestEnv(t, true, 60)
	_, other := newInflightTestClient(t, mr, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 2}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 0.99))
	var accepted atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	holds := make(chan *service.InflightReservation, 32)
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			gateway := []*service.BillingCacheService{svc, other}[i%2]
			r, err := gateway.ReserveTokenInflight(ctx, user, 0.30)
			if err != nil {
				if !errors.Is(err, service.ErrInflightBalanceBusy) {
					t.Errorf("unexpected rejection %v", err)
				}
				return
			}
			accepted.Add(1)
			holds <- r
		}()
	}
	close(start)
	wg.Wait()
	close(holds)
	require.Equal(t, int32(3), accepted.Load())
	require.Equal(t, int64(3), inflightCount(t, cache, user.ID))
	held := <-holds
	billed := held.Acquire()
	held.HandlerDone()
	_, err := other.ReserveTokenInflight(ctx, user, 0.30)
	require.ErrorIs(t, err, service.ErrInflightBalanceBusy)
	billed()
	next, err := other.ReserveTokenInflight(ctx, user, 0.30)
	require.NoError(t, err)
	next.HandlerDone()
	for hold := range holds {
		hold.HandlerDone()
	}
	unknown, err := other.ReserveTokenInflight(ctx, user, 0)
	require.NoError(t, err)
	require.NotNil(t, unknown)
	small, err := svc.ReserveTokenInflight(ctx, user, .001)
	require.NoError(t, err)
	small.HandlerDone()
	unknown.HandlerDone()
	require.Zero(t, inflightCount(t, cache, user.ID))
}

func TestInflightReservation_TextEstimateTolerance(t *testing.T) {
	mr, cache, svc := newInflightTestEnv(t, true, 60)
	// 切回内置网关后，独立网关尚未结算的费用仍须占用余额。
	_, builtin := newInflightTestClient(t, mr, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 2}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 0.5))

	for _, estimate := range []float64{1.500001, 5} {
		hold, err := svc.ReserveTokenInflight(ctx, user, estimate)
		require.ErrorIs(t, err, service.ErrInsufficientBalance)
		require.Nil(t, hold)
		require.Zero(t, inflightCount(t, cache, user.ID))
	}
	hold, err := svc.ReserveTokenInflight(ctx, user, 1.5)
	require.NoError(t, err)
	require.Equal(t, 1.5, hold.Amount())
	settle := hold.Acquire()
	hold.HandlerDone()
	_, err = builtin.ReserveTokenInflight(ctx, user, 0.01)
	require.ErrorIs(t, err, service.ErrInflightBalanceBusy)
	require.EqualValues(t, 1, inflightCount(t, cache, user.ID))
	settle()
	_, err = builtin.ReserveTokenInflight(ctx, user, 1.500001)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	next, err := builtin.ReserveTokenInflight(ctx, user, 1.5)
	require.NoError(t, err)
	require.NotNil(t, next)
	next.HandlerDone()
	require.Zero(t, inflightCount(t, cache, user.ID))
}

func TestInflightReservation_AvailableBalanceBoundary(t *testing.T) {
	_, cache, svc := newInflightTestEnv(t, true, 60)
	ctx := context.Background()
	user := &service.User{ID: 2}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 1.75))
	fixed, err := svc.ReserveInflight(ctx, user, nil, nil, 1)
	require.NoError(t, err)
	_, err = svc.ReserveTokenInflight(ctx, user, .750001)
	require.ErrorIs(t, err, service.ErrInflightBalanceBusy)
	text, err := svc.ReserveTokenInflight(ctx, user, .50)
	require.NoError(t, err)
	last, err := svc.ReserveInflight(ctx, user, nil, nil, .25)
	require.NoError(t, err)
	_, err = svc.ReserveTokenInflight(ctx, user, .01)
	require.ErrorIs(t, err, service.ErrInflightBalanceBusy)
	_, err = svc.ReserveInflight(ctx, user, nil, nil, .01)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Equal(t, int64(3), inflightCount(t, cache, user.ID))
	last.HandlerDone()
	text.HandlerDone()
	fixed.HandlerDone()
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 0))
	_, err = svc.ReserveTokenInflight(ctx, user, .01)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
}

// Both gateways share Redis. Expired media holds must not block a new request,
// even if the old task settles after the new reservation has been created.
func TestBalanceReservationTimeoutAcrossGateways(t *testing.T) {
	mr, cache, main := newInflightTestEnv(t, true, 900)
	_, gateway := newInflightTestClient(t, mr, true, 900)
	ctx := context.Background()
	user := &service.User{ID: 2}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 9.79947055))
	res, err := main.ReserveInflight(ctx, user, nil, nil, 8.8)
	require.NoError(t, err)
	id := res.KeepForAsync()
	res.HandlerDone()
	z, h := billingInflightKeys(user.ID)
	for _, key := range []string{z, h} {
		require.InDelta(t, (30 * time.Minute).Seconds(), mr.TTL(key).Seconds(), 1)
	}
	_, err = gateway.ReserveTokenInflight(ctx, user, 1)
	require.ErrorIs(t, err, service.ErrInflightBalanceBusy)
	mr.FastForward(30 * time.Minute)
	require.False(t, mr.Exists(z))
	require.False(t, mr.Exists(h))
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 9.79947055))
	next, err := gateway.ReserveTokenInflight(ctx, user, 1)
	require.NoError(t, err)
	require.NotNil(t, next)
	defer next.HandlerDone()
	require.NoError(t, main.ReleaseAsyncInflight(ctx, user.ID, id))
	require.EqualValues(t, 1, inflightCount(t, cache, user.ID))
}

type reservationTimeoutRepo struct{ service.SettingRepository }

func (reservationTimeoutRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	for _, k := range keys {
		if k == service.SettingKeyBalanceReservationTimeoutMinutes {
			return map[string]string{k: "1"}, nil
		}
	}
	return nil, nil
}

func TestConfiguredReservationLimitCapsStreamsAndAsync(t *testing.T) {
	ctx := context.Background()
	guard := service.NewCostGuardService(service.NewSettingService(reservationTimeoutRepo{}, nil))
	require.NoError(t, guard.Start(ctx))
	t.Cleanup(guard.Stop)
	mr, cache, svc := newInflightTestEnv(t, true, 900)
	user := &service.User{ID: 2}
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 10))
	live, err := svc.ReserveTokenInflight(ctx, user, 1)
	require.NoError(t, err)
	defer live.HandlerDone()
	media, err := svc.ReserveInflight(ctx, user, nil, nil, 8.5)
	require.NoError(t, err)
	require.NotEmpty(t, media.KeepForAsync())
	media.HandlerDone()
	require.EqualValues(t, 2, inflightCount(t, cache, user.ID))
	mr.FastForward(59 * time.Second)
	require.EqualValues(t, 2, inflightCount(t, cache, user.ID))
	mr.FastForward(time.Second)
	require.Zero(t, inflightCount(t, cache, user.ID))
}

func TestReservationTimeoutOnlyReleasesExpiredMember(t *testing.T) {
	_, cache, _ := newInflightTestEnv(t, true, 900)
	ctx := context.Background()
	for id, amount := range map[string]float64{"long": 2, "short": 7.5} {
		allowed, _, err := cache.ReserveInflightBalance(ctx, 2, id, amount, 10, 30*time.Minute)
		require.NoError(t, err)
		require.True(t, allowed)
	}
	z, h := billingInflightKeys(2)
	require.NoError(t, cache.rdb.ZAdd(ctx, z, redis.Z{Score: float64(time.Now().UnixMilli() - 1), Member: "short"}).Err())
	allowed, previous, err := cache.ReserveInflightBalance(ctx, 2, "next", 8, 10, time.Minute)
	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, 2.0, previous)
	require.Equal(t, map[string]string{"long": "2", "next": "8"}, cache.rdb.HGetAll(ctx, h).Val())
	require.EqualValues(t, 2, inflightCount(t, cache, 2))
}
