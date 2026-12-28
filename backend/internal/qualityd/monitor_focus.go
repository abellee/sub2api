package qualityd

import "sort"

// Keep one seat for strong history and one for the longest wait. Rotate only
// new assignments. Existing sessions can finish on a source after it rotates out.
func (states monitorStore) focusTrials(now int64) {
	const rotation = 10 * 60
	groups := map[int64][]*monitorState{}
	for _, v := range states {
		r := &v.Row
		pending := false
		for _, m := range r.Members {
			if m.Available && r.accountAction(m.ID) == MonitorTrial {
				pending = true
				break
			}
		}
		if !pending {
			r.TrialFocused = false
			v.TrialFocus = 0
			continue
		}
		groups[r.Group] = append(groups[r.Group], v)
	}
	for _, pool := range groups {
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
	}
}
