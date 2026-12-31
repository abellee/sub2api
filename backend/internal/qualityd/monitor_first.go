package qualityd

import (
	"fmt"
	"maps"
	"math"
	"slices"
)

const AccountFirstSamples = monitorRounds

// A slow account can be hidden by its siblings' traffic. Keep the last
// 20 valid requests separately from the source's 20 monitoring rounds.
type AccountFirst struct {
	Window                MonitorWindow
	Average               float64
	RestoreAt, TrialSince int64
	Reason                string
}

func (m *MonitorRow) syncAccountFirst(now int64) {
	if m.Plan.FirstMaxSeconds == 0 {
		m.AccountFirst, m.AccountThrough = nil, 0
		return
	}
	maps.DeleteFunc(m.AccountFirst, func(id int64, _ *AccountFirst) bool {
		return !slices.ContainsFunc(m.Members, func(a MonitorMember) bool { return a.ID == id })
	})
	if m.Paused && !m.hasTemporary(now) {
		m.AccountThrough = 0
		return
	}
	if m.AccountThrough == 0 {
		m.AccountThrough = now / 60 * 60
	}
	for id, a := range m.AccountFirst {
		if a.RestoreAt > 0 && !m.Demoted && (a.RestoreAt <= now || m.firstImpact(id) == allowTraffic) {
			a.RestoreAt, a.TrialSince = 0, now
			a.Window, a.Average = MonitorWindow{}, 0
		}
	}
}

func (m *MonitorRow) requestAccountFirst(r *TrafficRequest, now int64) {
	if m.AccountThrough == 0 || now/60*60 <= m.AccountThrough {
		return
	}
	r.AccountFrom, r.AccountThrough = m.AccountThrough, now/60*60
	for id, a := range m.AccountFirst {
		if a.TrialSince > r.AccountFrom {
			if r.TrialSince == nil {
				r.TrialSince = map[int64]int64{}
			}
			r.TrialSince[id] = a.TrialSince
		}
	}
}

func (r TrafficRequest) AccountStart(id int64) int64 {
	return max(r.AccountFrom, r.TrialSince[id])
}

func (m *MonitorRow) recordAccountFirst(r TrafficReading, now int64) {
	if r.AccountThrough <= r.AccountFrom || r.AccountFrom != m.AccountThrough || r.AccountThrough > now {
		return
	}
	m.AccountThrough = r.AccountThrough
	for _, member := range m.Members {
		id := member.ID
		samples := r.AccountMS[id]
		if len(samples) == 0 {
			continue
		}
		a := m.AccountFirst[id]
		if a == nil {
			if m.AccountFirst == nil {
				m.AccountFirst = map[int64]*AccountFirst{}
			}
			a = &AccountFirst{}
			m.AccountFirst[id] = a
		}
		// A reading already in flight when a trial began must not prove recovery.
		if a.RestoreAt > 0 && m.TemporaryUntil[id] <= now || a.TrialSince > r.AccountStart(id) {
			continue
		}
		p := m.Plan
		for _, ms := range samples {
			a.Window.record(float64(ms)/1000, p.FirstMaxSeconds, 0, false)
		}
		var total float64
		for _, v := range a.Window.Values {
			total += math.Round(v * 1000)
		}
		a.Average = total / (1000 * float64(len(a.Window.Values)))
		n := len(a.Window.Values)
		if a.RestoreAt > 0 {
			continue
		}
		if n < monitorRounds {
			if a.TrialSince == 0 || p.GroupFirstMaxSeconds == 0 || n < fastTrialSamples ||
				slices.ContainsFunc(a.Window.Values, func(v float64) bool { return v > min(p.FirstMaxSeconds, p.GroupFirstMaxSeconds) }) {
				continue
			}
		}
		slow := a.Average > p.FirstMaxSeconds
		frequent := a.Window.Low >= p.FirstLowPercent
		if a.TrialSince == 0 && !(slow && frequent) {
			continue
		}
		impact := m.firstImpact(id)
		if (slow || frequent) && impact == impactUnknown {
			continue
		}
		a.TrialSince = 0
		if !slow && !frequent || impact == allowTraffic {
			a.Reason = ""
			continue
		}
		a.RestoreAt = now + int64(p.RestoreMinutes)*60
		a.Reason = fmt.Sprintf("近 20 次平均首字 %.2f 秒，超过 %g 秒的占比 %d%%（阈值 %d%%）", a.Average, p.FirstMaxSeconds, a.Window.Low, p.FirstLowPercent)
	}
}

// Only normal sources can apply an individual account action. A source
// stop, demotion or recovery trial always retains its own routing rules.
func (m *MonitorRow) accountAction(id int64) string {
	if m.Paused {
		if m.Warning {
			return ""
		}
		return MonitorStop
	}
	if m.Demoted {
		return MonitorLow
	}
	if m.Trial != nil {
		if !m.Trial.Unrestricted {
			return MonitorTrial
		}
		return ""
	}
	if a := m.AccountFirst[id]; a != nil {
		if a.RestoreAt > 0 {
			return MonitorLow
		}
		if a.TrialSince > 0 {
			return MonitorTrial
		}
	}
	return ""
}
