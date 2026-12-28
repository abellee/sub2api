package qualityd

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMonitorFocusRotatesAndPreservesTrialProgress(t *testing.T) {
	states := monitorStore{}
	for i, key := range []string{"old", "next", "strong", "healthy"} {
		id := int64(i + 1)
		row := MonitorRow{MonitorTarget: MonitorTarget{Target: Target{Point: Point{Group: 8, Account: id}}, Plan: monitorTestPlan(), Available: true, Members: []MonitorMember{{ID: id, Available: true}}}, ObserveSince: 100 + id}
		if i != 3 {
			row.Trial = &CacheTrial{Samples: 7}
		}
		if key == "strong" {
			row.History = CacheHistory{Rate: 98, Samples: 100}
		}
		states[key] = &monitorState{Row: row}
	}
	states.protectLastSource(nil)
	states.focusTrials(1000)
	u := states.update()
	require.Len(t, u.Trials[8], 2)
	require.Equal(t, []int64{1}, u.Trials[8][0].Accounts)
	require.Equal(t, []int64{3}, u.Trials[8][1].Accounts)
	require.Equal(t, MonitorTrial, u.Actions[8][2])
	states.focusTrials(1599)
	require.True(t, states["old"].Row.TrialFocused)
	states.focusTrials(1600)
	require.True(t, states["next"].Row.TrialFocused)
	require.False(t, states["old"].Row.TrialFocused)
	require.Equal(t, 7, states["old"].Row.Trial.Samples)
	states["healthy"].Row.Demoted = true
	states.protectLastSource(nil)
	require.True(t, states["strong"].Row.Trial.Unrestricted)
	states["healthy"].Row.Demoted = false
	states.protectLastSource(nil)
	require.False(t, states["strong"].Row.Trial.Unrestricted)
}

func TestMonitorConcentratedAndPassiveTraffic(t *testing.T) {
	p := monitorTestPlan()
	p.FirstMaxSeconds = 15
	p.TimedCache = TimedCachePolicy{Minutes: 5, MinSamples: 20, Low: 85, Stop: 70}
	for _, issue := range []string{"", "需要直连 HTTPS 地址"} {
		m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p, Issue: issue}}
		m.syncAccountFirst(600)
		req, ok := m.trafficRequest("src", 660)
		require.True(t, ok)
		require.Equal(t, int64(600), req.AccountFrom)
		record := func(at, largest int64) {
			m.recordNormalTraffic(TrafficReading{TrafficRequest: TrafficRequest{WindowFrom: at - 300, WindowThrough: at}, Window: &MonitorCache{Samples: 25, Rate: 67}, WindowTokens: 1000, WindowHits: 670, LargestMiss: largest}, at)
		}
		record(660, 230)
		record(720, 230)
		require.True(t, m.Demoted)
		require.False(t, m.Paused)
		require.Contains(t, m.Reason, "单一会话")
		record(780, 100)
		require.False(t, m.Paused)
		record(840, 100)
		require.Equal(t, issue == "", m.Paused)
		if issue != "" {
			m.observe(900, "")
			require.NotNil(t, m.Trial)
			m.recordTrial(TrafficReading{Window: &MonitorCache{Samples: 20}, WindowTokens: 1000, WindowHits: 900}, 960)
			require.False(t, m.Paused || m.Demoted)
			require.Nil(t, m.Trial)
		}
	}
}

func TestMonitorRatingsFollowGroupAndAccount(t *testing.T) {
	rating := MonitorRating{Score: 90, Through: 100}
	state := monitorStore{"source": {Row: MonitorRow{MonitorTarget: MonitorTarget{Target: Target{Point: Point{Group: 8}}, Members: []MonitorMember{{ID: 12, Ratings: map[string]MonitorRating{"m": rating}}}}}}}
	require.Equal(t, rating, state.update().Ratings[8]["m"][12])
}
