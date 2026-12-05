package lottery

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAirdropProbabilityBoundariesAndSchedule(t *testing.T) {
	c := AirdropConfig{Name: "drop", Mode: "once", Date: "2026-12-05", StartTime: "23:00", EndTime: "01:00", StaySeconds: 60, Prizes: []AirdropPrize{{ItemID: 1, Quantity: 2, Probability: 250000}, {ItemID: 2, Quantity: 1, Probability: 500000}}, NotifyStart: []string{"browser"}, NotifyEnd: []string{"group"}}
	require.NoError(t, c.Validate())
	for _, n := range []int{0, 249999} {
		require.EqualValues(t, 1, c.Pick(n).ItemID)
	}
	for _, n := range []int{250000, 749999} {
		require.EqualValues(t, 2, c.Pick(n).ItemID)
	}
	for _, n := range []int{-1, 750000, 999999, 1000000} {
		require.Nil(t, c.Pick(n))
	}
	day, _ := time.ParseInLocation("2006-01-02", c.Date, Beijing())
	start, end := c.Window(day)
	require.Equal(t, 2*time.Hour, end.Sub(start))
	require.Equal(t, "2026-12-06", end.Format("2006-01-02"))
	c.Prizes[1].Probability = 750001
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
