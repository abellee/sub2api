package store_test

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"
)

func weightedAirdrop(t *testing.T, s *store.Store, modify func(*lottery.AirdropConfig)) (lottery.AirdropConfig, int64) {
	t.Helper()
	item, err := s.UpsertItem("instant-item", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c := lottery.AirdropConfig{Name: "Instant", Enabled: true, Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, ConditionMatch: lottery.MatchAll, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "Supply", PrizeType: lottery.PrizeItem, Value: 1, Stock: 1}}}
	modify(&c)
	c, err = s.SaveAirdrop(context.Background(), c)
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(context.Background(), time.Now()))
	tx, err := s.Begin()
	require.NoError(t, err)
	var run int64
	require.NoError(t, tx.QueryRow(`SELECT id FROM airdrop_runs WHERE config_id=$1`, c.ID).Scan(&run))
	require.NoError(t, tx.Rollback())
	makeAirdropActive(t, s, run)
	return c, run
}

func TestInstantAirdropChecksConditionsVisibilityAndChargesPointsOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.MaxParticipants = 1
		c.Visibility = lottery.Visibility{Mode: lottery.VisibilityPartial, AllowedEmails: []string{"user2@example.test"}}
		c.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionRegisteredDays, MinRegisteredDays: 7, BonusMode: lottery.BonusAuto}, {Dimension: lottery.DimensionPointsSpend, Threshold: 10, BonusMode: lottery.BonusNone}}
	})
	_, _, err := s.GrantPoints(2, 20, "test", "test", "initial", "", nil)
	require.NoError(t, err)
	now := time.Now().AddDate(0, 0, -10)
	points := int64(20)
	usage := &lottery.UserUsage{UserID: 2, Email: "other@example.test", RegisteredAt: &now, PointsBalance: &points}
	_, err = s.ClaimAirdrop(ctx, 2, run, usage)
	require.ErrorIs(t, err, store.ErrNotVisible)
	usage.Email = "user2@example.test"
	usage.RegisteredAt = nil
	_, err = s.ClaimAirdrop(ctx, 2, run, usage)
	require.ErrorIs(t, err, store.ErrNotEligible)
	usage.RegisteredAt = &now
	_, _, _, err = s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, usage, "paid-entry")
	require.NoError(t, err)
	receipt, err := s.ClaimAirdrop(ctx, 2, run, usage)
	require.NoError(t, err)
	require.True(t, receipt.Won)
	require.Positive(t, receipt.GrantID)
	require.Equal(t, 1, receipt.Quantity)
	again, err := s.ClaimAirdrop(ctx, 2, run)
	require.NoError(t, err)
	require.Equal(t, receipt, again)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 10, balance.Balance)
	_, err = s.ClaimAirdrop(ctx, 3, run, &lottery.UserUsage{UserID: 3, Email: usage.Email, RegisteredAt: &now, PointsBalance: &points})
	require.ErrorIs(t, err, store.ErrActivityFull)
}

func TestInstantAirdropConcurrentUsersNeverExceedStockOrCapacity(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.MaxParticipants = 4
		c.Prizes[0].Stock = 2
	})
	var wg sync.WaitGroup
	for i := int64(2); i < 18; i++ {
		wg.Add(1)
		go func(uid int64) {
			defer wg.Done()
			_, err := s.ClaimAirdrop(ctx, uid, run)
			if err != nil && err != store.ErrActivityFull {
				t.Errorf("claim: %v", err)
			}
		}(i)
	}
	wg.Wait()
	tx, err := s.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var count, wins int
	require.NoError(t, tx.QueryRow(`SELECT count(*),count(*) FILTER(WHERE (result->>'won')::boolean) FROM airdrop_claims WHERE run_id=$1`, run).Scan(&count, &wins))
	require.LessOrEqual(t, count, 4)
	require.GreaterOrEqual(t, count, 2)
	require.Equal(t, 2, wins)
	var granted int
	require.NoError(t, tx.QueryRow(`SELECT COALESCE(sum(quantity),0) FROM item_grants`).Scan(&granted))
	require.Equal(t, 2, granted)
}

func TestInstantAirdropBlacklistAndSharedRepeatRules(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, first := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.RepeatGroup = "shared"
		c.RepeatPolicy = lottery.RepeatWinOnce
		c.Blacklist = []string{"USER2@example.test"}
	})
	usage := &lottery.UserUsage{UserID: 2, Email: "user2@example.test"}
	receipt, err := s.ClaimAirdrop(ctx, 2, first, usage)
	require.NoError(t, err)
	require.False(t, receipt.Won)
	_, second := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.RepeatGroup = "shared"; c.RepeatPolicy = lottery.RepeatWinOnce })
	receipt, err = s.ClaimAirdrop(ctx, 2, second, usage)
	require.NoError(t, err)
	require.True(t, receipt.Won)
	_, third := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.RepeatGroup = "shared"; c.RepeatPolicy = lottery.RepeatWinOnce })
	_, err = s.ClaimAirdrop(ctx, 2, third, usage)
	require.ErrorIs(t, err, store.ErrRepeatWin)
	hit, err := s.HasUserRecordInRepeatSet("win", "shared", nil, 2)
	require.NoError(t, err)
	require.True(t, hit)
	_, fourth := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.RepeatGroup = "shared"; c.RepeatPolicy = lottery.RepeatJoinOnce })
	_, err = s.ClaimAirdrop(ctx, 2, fourth, usage)
	require.ErrorIs(t, err, store.ErrRepeatJoin)
}

func TestAirdropRepeatedMissesThenWinsAndPerUserLimit(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.MaxParticipants = 1
		c.MaxWinsPerUser = 2
		c.RepeatPolicy = lottery.RepeatJoinOnce
		c.ShowParticipantCount = true
		c.Prizes[0].Stock = 5
		c.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 10, BonusMode: lottery.BonusNone}}
		c.Blacklist = []string{"blocked@example.test"}
	})
	_, _, err := s.GrantPoints(2, 100, "test", "test", "repeat", "", nil)
	require.NoError(t, err)
	points := int64(100)
	usage := &lottery.UserUsage{UserID: 2, Email: "blocked@example.test", PointsBalance: &points}
	_, _, _, err = s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, usage, "paid-entry")
	require.NoError(t, err)
	for _, key := range []string{"miss-1", "miss-2"} {
		_, err = s.EnterAirdropWithUsage(ctx, 2, run, usage, "search-"+key)
		require.NoError(t, err)
		receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, key)
		require.NoError(t, err)
		require.False(t, receipt.Won)
		require.Zero(t, receipt.Wins)
		replay, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, key)
		require.NoError(t, err)
		require.Equal(t, receipt, replay)
	}
	available, err := s.AirdropAvailable(ctx, c, run, 2)
	require.NoError(t, err)
	require.True(t, available)
	available, err = s.AirdropAvailable(ctx, c, run, 3)
	require.NoError(t, err)
	require.False(t, available)
	usage.Email = "allowed@example.test"
	for i, key := range []string{"win-1", "win-2"} {
		_, err = s.EnterAirdropWithUsage(ctx, 2, run, usage, "search-"+key)
		require.NoError(t, err)
		receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, key)
		require.NoError(t, err)
		require.True(t, receipt.Won)
		require.Equal(t, i+1, receipt.Wins)
		require.Equal(t, 2, receipt.MaxWinsPerUser)
	}
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, usage, "search-after-win-limit")
	require.NoError(t, err)
	empty, err := s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, "over-limit")
	require.NoError(t, err)
	require.False(t, empty.Won)
	require.Equal(t, 2, empty.Wins)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 50, balance.Balance)
	tx, err := s.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var attempts, people, grants int
	require.NoError(t, tx.QueryRow(`SELECT count(*),count(DISTINCT user_id) FROM airdrop_claims WHERE run_id=$1`, run).Scan(&attempts, &people))
	require.Equal(t, 5, attempts)
	require.Equal(t, 1, people)
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM item_grants WHERE user_id=2`).Scan(&grants))
	require.Equal(t, 2, grants)
	active, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, active, 1)
	require.Equal(t, 2, active[0].Wins)
}
func TestAirdropConcurrentAttemptsCannotExceedWinLimit(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.MaxWinsPerUser = 2
		c.MaxParticipants = 1
		c.Prizes[0].Stock = 20
		c.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 1, BonusMode: lottery.BonusNone}}
	})
	_, _, err := s.GrantPoints(2, 100, "test", "test", "concurrent", "", nil)
	require.NoError(t, err)
	points := int64(100)
	_, _, _, err = s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	_, err = s.EnterAirdrop(ctx, 2, run)
	require.NoError(t, err)
	for round := range 2 {
		_, err = s.EnterAirdropWithUsage(ctx, 2, run, &lottery.UserUsage{UserID: 2, PointsBalance: &points}, fmt.Sprintf("search-%d", round))
		require.NoError(t, err)
		var wg sync.WaitGroup
		for i := range 12 {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, err := s.ClaimAirdropAttempt(ctx, 2, run, &lottery.UserUsage{UserID: 2, PointsBalance: &points}, nil, fmt.Sprintf("key-%d-%d", round, i))
				if err != nil && err != store.ErrAirdropSearchRequired {
					t.Errorf("open: %v", err)
				}
			}(i)
		}
		wg.Wait()
	}
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, page.TotalQuantity)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 98, balance.Balance)
}
func TestAirdropMigratesOldReceiptsWithoutRedrawing(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.MaxParticipants = 1; c.Prizes[0].Stock = 3 })
	require.Equal(t, 1, c.WinLimit())
	receipt, err := s.ClaimAirdrop(ctx, 2, run)
	require.NoError(t, err)
	require.True(t, receipt.Won)
	tx, err := s.Begin()
	require.NoError(t, err)
	var database string
	require.NoError(t, tx.QueryRow("SELECT current_database()").Scan(&database))
	_, err = tx.Exec(`ALTER TABLE airdrop_claims DROP CONSTRAINT airdrop_claims_pkey; ALTER TABLE airdrop_claims DROP COLUMN attempt_id; ALTER TABLE airdrop_claims ADD PRIMARY KEY(run_id,user_id)`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	dsn, err := url.Parse(os.Getenv("LOTTERYD_TEST_PG_DSN"))
	require.NoError(t, err)
	dsn.Path = "/" + database
	reopened, err := store.Open(dsn.String())
	require.NoError(t, err)
	defer reopened.Close()
	again, err := reopened.ClaimAirdrop(ctx, 2, run)
	require.NoError(t, err)
	require.Equal(t, receipt, again)
	empty, err := reopened.ClaimAirdropAttempt(ctx, 2, run, &lottery.UserUsage{UserID: 2}, nil, "new-key")
	require.NoError(t, err)
	require.False(t, empty.Won)
}
