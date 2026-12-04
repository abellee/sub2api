package effects

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestItemTimeWindowDailyDateAndDateRangeUseBeijingTime(t *testing.T) {
	for _, w := range []ItemTimeWindow{
		{Mode: "daily", StartTime: "09:00", EndTime: "18:00"},
		{Mode: "date", StartDate: "2026-12-05", StartTime: "09:00", EndTime: "18:00"},
		{Mode: "date_range", StartDate: "2026-12-05", EndDate: "2026-12-07", StartTime: "09:00", EndTime: "18:00"},
	} {
		require.NoError(t, w.Validate())
		for _, tc := range []struct {
			at      string
			matches bool
		}{
			{"2026-12-05T00:59:59Z", false}, {"2026-12-05T01:00:00Z", true},
			{"2026-12-05T09:59:59Z", true}, {"2026-12-05T10:00:00Z", false},
		} {
			at, err := time.Parse(time.RFC3339, tc.at)
			require.NoError(t, err)
			require.Equal(t, tc.matches, w.Matches(at), "%s %s", w.Mode, tc.at)
		}
	}
	w := ItemTimeWindow{Mode: "date_range", StartDate: "2026-12-05", EndDate: "2026-12-07", StartTime: "09:00", EndTime: "18:00"}
	for _, day := range []int{4, 5, 6, 7, 8} {
		require.Equal(t, day >= 5 && day <= 7, w.Matches(time.Date(2026, 12, day, 12, 0, 0, 0, itemTimeZone)))
	}
}

func TestItemTimeWindowOvernightBelongsToStartingDateAndEqualClocksMean24Hours(t *testing.T) {
	w := ItemTimeWindow{Mode: "date", StartDate: "2026-12-05", StartTime: "22:00", EndTime: "02:00"}
	for _, tc := range []struct {
		day, hour int
		matches   bool
	}{
		{5, 1, false}, {5, 21, false}, {5, 22, true}, {6, 1, true}, {6, 2, false}, {6, 22, false},
	} {
		require.Equal(t, tc.matches, w.Matches(time.Date(2026, 12, tc.day, tc.hour, 0, 0, 0, itemTimeZone)), "%+v", tc)
	}
	w.StartTime, w.EndTime = "00:00", "00:00"
	require.True(t, w.Matches(time.Date(2026, 12, 5, 23, 59, 59, 0, itemTimeZone)))
	require.False(t, w.Matches(time.Date(2026, 12, 6, 0, 0, 0, 0, itemTimeZone)))
}

func TestItemTimeWindowRejectsInvalidDatesAndDoesNotBypassOtherScopeDimensions(t *testing.T) {
	for _, w := range []ItemTimeWindow{
		{Mode: "daily", StartTime: "24:00", EndTime: "18:00"},
		{Mode: "daily", StartTime: "9:00", EndTime: "18:00"},
		{Mode: "date", StartDate: "2026-02-30", StartTime: "09:00", EndTime: "18:00"},
		{Mode: "date_range", StartDate: "2026-12-07", EndDate: "2026-12-05", StartTime: "09:00", EndTime: "18:00"},
		{Mode: "weekly", StartTime: "09:00", EndTime: "18:00"},
	} {
		require.Error(t, w.Validate())
		require.False(t, w.Matches(time.Now()))
	}
	s := ItemUsageScope{TimeWindow: &ItemTimeWindow{Mode: "daily", StartTime: "09:00", EndTime: "18:00"}}
	at := time.Date(2026, 12, 5, 12, 0, 0, 0, itemTimeZone)
	// All dimensions skip missing or invalid request facts, while the time window still applies.
	require.True(t, s.MatchesAt(map[string]string{"group_id": "not-a-number"}, at))
	require.False(t, s.MatchesAt(nil, at.Add(8*time.Hour)))
	s.Models = []string{"neon"}
	require.False(t, s.MatchesAt(nil, at))
	require.True(t, s.MatchesAt(map[string]string{"model": "neon"}, at))
}
