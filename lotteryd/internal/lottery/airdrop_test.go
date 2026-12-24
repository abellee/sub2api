package lottery

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAirdropProbabilityBoundariesAndSchedule(t *testing.T) {
	c := AirdropConfig{Name: "drop", Mode: "once", Date: "2026-12-05", StartTime: "23:00", EndTime: "01:00", StaySeconds: 60, Prizes: []AirdropPrize{{ItemID: 1, Quantity: 2, Probability: 250000}, {ItemID: 2, Quantity: 1, Probability: 500000}}, NotifyStart: []string{"browser"}, NotifyEnd: []string{"group"}}
	require.NoError(t, c.Validate())
	for _, effect := range []string{"", "classic", "military"} {
		c.Effect = effect
		require.NoError(t, c.Validate())
	}
	c.Effect = "unsupported"
	require.Error(t, c.Validate())
	c.Effect = "military"
	for _, n := range []int{0, 249999} {
		require.EqualValues(t, 1, c.Pick(n).ItemID)
	}
	for _, n := range []int{250000, 499999} {
		require.EqualValues(t, 2, c.Pick(n).ItemID)
	}
	for _, n := range []int{-1, 500000, 999999, 1000000} {
		require.Nil(t, c.Pick(n))
	}
	day, _ := time.ParseInLocation("2006-01-02", c.Date, Beijing())
	start, end := c.Window(day)
	require.Equal(t, 2*time.Hour, end.Sub(start))
	require.Equal(t, "2026-12-06", end.Format("2006-01-02"))
	c.Prizes[1].Probability = 750001
	require.NoError(t, c.Validate())
	c.Prizes[1].Probability = 1000001
	require.Error(t, c.Validate())
	c.Prizes[1].Probability = 500000
	c.Prizes[1].ItemID = 1
	require.Error(t, c.Validate())
	c.Prizes[1].ItemID = 2
	c.StaySeconds = 0
	require.Error(t, c.Validate())
	c.StaySeconds = 60
	c.NotifyEnd = []string{"group", "group"}
	require.Error(t, c.Validate())
	c.NotifyEnd = nil
	c.Date = "2026-02-30"
	require.Error(t, c.Validate())
}

func TestAirdropAudienceFailsClosedAndRejectsPublicNotifications(t *testing.T) {
	c := AirdropConfig{Name: "Supply", Mode: "daily", StartTime: "09:00", EndTime: "18:00", StaySeconds: 60, Prizes: []AirdropPrize{{ItemID: 1, Quantity: 1}}}
	require.True(t, c.AllowsUser(2))
	c.Audience = "users"
	require.Error(t, c.Validate())
	c.UserIDs = []int64{2}
	require.NoError(t, c.Validate())
	require.True(t, c.AllowsUser(2))
	require.False(t, c.AllowsUser(0))
	require.False(t, c.AllowsUser(99))
	c.NotifyStart = []string{"group"}
	require.Error(t, c.Validate())
	c.NotifyStart = []string{"browser"}
	for _, channels := range [][]string{{"group"}, {"browser", "browser"}, {"email"}} {
		c.NotifyPreview = channels
		require.Error(t, c.Validate())
	}
	c.NotifyPreview = []string{"browser"}
	require.NoError(t, c.Validate())
	for _, ids := range [][]int64{{0}, {-1}, {2, 2}, {9007199254740992}, make([]int64, 501)} {
		c.UserIDs = ids
		require.Error(t, c.Validate())
	}
	c.Audience = "unknown"
	c.UserIDs = nil
	require.False(t, c.AllowsUser(2))
	require.Error(t, c.Validate())
	c.Audience = "all"
	c.UserIDs = []int64{2}
	require.Error(t, c.Validate())
	c.UserIDs = nil
	c.LidImageAsset = "https://example.test/image.png"
	require.Error(t, c.Validate())
}
