package qualityd

import (
	"sort"

	"github.com/Wei-Shaw/sub2api/internal/scheduling"
)

type TrialPlan struct {
	Through int64
	Focused bool
	Weight  float64
}

// Only expose measurements for eligible trials. Source IDs are local account
// IDs, never the upstream URL or the credential-derived monitor key.
func (v *monitorState) trialEvidence(accounts []int64) scheduling.Trial {
	r := v.Row
	t := scheduling.Trial{Source: scheduling.Source{Group: r.Group, ID: r.Members[0].ID}, LastFocus: v.TrialFocus, Focused: r.TrialFocused,
		HistorySamples: r.History.Samples, HistoryRate: r.History.Rate, Target: r.Plan.TimedCache.MinSamples, FirstMaxMS: r.Plan.FirstMaxSeconds * 1000}
	if c := r.Trial; c != nil {
		t.Since = r.ObserveSince
		t.CacheMin = r.Plan.cacheThreshold()
		t.Samples, t.Rate = c.Samples, c.Rate
		if r.VerifyFirst {
			t.FirstTarget = monitorRounds
			t.FirstSamples, t.FirstMS = c.FirstSamples, c.FirstMS
		}
	} else {
		t.FirstTarget = monitorRounds
		for _, id := range accounts {
			a := r.AccountFirst[id]
			if t.Since == 0 || a.TrialSince < t.Since {
				t.Since = a.TrialSince
			}
			if len(a.Window.Values) > t.FirstSamples {
				t.FirstSamples, t.FirstMS = len(a.Window.Values), a.Average*1000
			}
		}
	}
	return t
}

// A membership change may remove one of the chosen sources between ticks.
// Fall back as a whole group until the next plan covers the current pool.
func applyTrialPlan(pool []*monitorState, now int64) bool {
	count := 0
	for _, v := range pool {
		p := v.Row.TrialPlan
		if p == nil || now-p.Through >= scheduling.Lifetime {
			return false
		}
		if p.Focused {
			count++
		}
	}
	if count != min(2, len(pool)) {
		return false
	}
	for _, v := range pool {
		chosen := v.Row.TrialPlan.Focused
		if chosen && !v.Row.TrialFocused {
			v.TrialFocus = now
		}
		v.Row.TrialFocused = chosen
	}
	return true
}

// Keep one seat for strong history and one for the longest wait. Rotate only
// new assignments. Existing sessions can finish on a source after it rotates out.
func (states monitorStore) focusTrials(now int64) {
	const rotation = 10 * 60
	groups := map[int64][]*monitorState{}
	for _, v := range states {
		r := &v.Row
		if r.Trial != nil {
			r.Trial.ExtraPercent = 0
		}
		pending := false
		for _, m := range r.Members {
			if m.Available && r.accountAction(m.ID) == MonitorTrial {
				pending = true
				break
			}
		}
		if !pending {
			r.TrialPlan = nil
			r.TrialFocused = false
			v.TrialFocus = 0
			continue
		}
		groups[r.Group] = append(groups[r.Group], v)
	}
	for _, pool := range groups {
		if applyTrialPlan(pool, now) {
			boostCacheTrial(pool, now)
			continue
		}
		for _, v := range pool {
			v.Row.TrialPlan = nil
		}
		// Keep the original start across restarts and use account ID to resolve ties.
		waited := func(v *monitorState) int64 {
			if v.TrialFocus > 0 {
				return v.TrialFocus
			}
			if v.Row.Trial != nil {
				return v.Row.ObserveSince
			}
			start := now
			for _, a := range v.Row.AccountFirst {
				if a.TrialSince > 0 {
					start = min(start, a.TrialSince)
				}
			}
			return start
		}
		active := func(v *monitorState) bool { return v.Row.TrialFocused && now-v.TrialFocus < rotation }
		sort.Slice(pool, func(i, j int) bool {
			a, b := pool[i], pool[j]
			if active(a) != active(b) {
				return active(a)
			}
			if waited(a) != waited(b) {
				return waited(a) < waited(b)
			}
			return a.Row.Members[0].ID < b.Row.Members[0].ID
		})
		if len(pool) > 2 && !active(pool[1]) {
			best := 1
			for i := 2; i < len(pool); i++ {
				if pool[i].Row.trialWeight() > pool[best].Row.trialWeight() {
					best = i
				}
			}
			pool[1], pool[best] = pool[best], pool[1]
		}
		for i, v := range pool {
			if i < 2 && !active(v) {
				v.TrialFocus = now
			}
			v.Row.TrialFocused = i < 2
		}
		boostCacheTrial(pool, now)
	}
}

// Keep the ordinary draw for every kind of trial. Only one focused source
// receives the extra share, regardless of how many clones it has.
func boostCacheTrial(pool []*monitorState, now int64) {
	var best *MonitorRow
	for _, v := range pool {
		r := &v.Row
		t := r.Trial
		if r.Plan.groupTrafficEnabled() || !r.TrialFocused || t == nil || !r.strongHistory(now) || t.Samples >= 5 && t.Rate < r.Plan.cacheThreshold() {
			continue
		}
		if len(pool) < 3 && now-r.ObserveSince < 10*60 {
			continue
		}
		if best == nil || t.Samples > best.Trial.Samples ||
			t.Samples == best.Trial.Samples && r.Members[0].ID < best.Members[0].ID {
			best = r
		}
	}
	if best == nil {
		return
	}
	wait := now - best.ObserveSince
	best.Trial.ExtraPercent = 5
	if wait >= 30*60 || len(pool) >= 3 && wait >= 10*60 {
		best.Trial.ExtraPercent = 10
	}
}
