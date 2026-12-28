package schedulerd

import (
	"math"
	"sort"

	s "github.com/Wei-Shaw/sub2api/internal/scheduling"
)

// Retain 40/30/30. Within the latency component, treat sustained slow
// responses more severely than a few outliers hidden by a good median.
func score(e s.Evidence) float64 {
	slowShare := float64(e.Slow) / float64(max(1, e.First))
	median := 5000 / (5000 + e.MedianMS)
	// Discount the median term as the proportion above 15s rises.
	penalty := 30 * .7 * min(1, float64(e.First)/20) * median * slowShare
	return max(0, math.Round((e.Baseline()-penalty)*100)/100)
}

func Build(r s.Request) s.Plan {
	p := s.Plan{Version: s.Version, Through: r.Through}
	for _, e := range r.Accounts {
		value := score(e)
		// Bias is consumed by both gateway selection paths. Keep under-sampled
		// accounts close to neutral while giving established peers more separation.
		confidence := min(1, float64(e.Outputs+e.Failed)/40)
		bias := max(-.7, min(.3, (value-70)/100*(1+.25*confidence)))
		p.Ratings = append(p.Ratings, s.Rating{Key: e.Key, Score: &value, Bias: &bias})
	}
	groups := map[int64][]int{}
	for i, t := range r.Trials {
		groups[t.Group] = append(groups[t.Group], i)
		rate := t.HistoryRate / 100
		confidence := min(1, float64(t.HistorySamples)/float64(max(1, t.Target)))
		weight := 1 + 4*confidence*math.Pow(rate, 4)
		if progress(t) >= .5 {
			weight = 5
		}
		p.Trials = append(p.Trials, s.Assignment{Source: t.Source, Weight: weight})
	}
	for _, ids := range groups {
		focus(r, ids, p.Trials)
	}
	return p
}

// Progress counts only the current trial. Both gates must be on track.
func progress(t s.Trial) float64 {
	value := 1.
	if t.CacheMin > 0 {
		if t.Samples == 0 || t.Rate < t.CacheMin {
			return 0
		}
		value = min(value, float64(t.Samples)/float64(max(1, t.Target)))
	}
	if t.FirstTarget > 0 {
		if t.FirstSamples == 0 || t.FirstMS > t.FirstMaxMS {
			return 0
		}
		value = min(value, float64(t.FirstSamples)/float64(t.FirstTarget))
	}
	if t.CacheMin == 0 && t.FirstTarget == 0 {
		return 0
	}
	return value
}

func focus(r s.Request, ids []int, out []s.Assignment) {
	// Reserve one seat for a long wait; a completed ten-minute turn goes
	// behind waiting sources, even if no requests landed in that turn.
	const rotation = 600
	since := func(t s.Trial) int64 {
		if t.LastFocus > 0 {
			return t.LastFocus
		}
		return t.Since
	}
	current := func(t s.Trial) bool { return t.Focused && r.Through-t.LastFocus < rotation }
	sort.Slice(ids, func(i, j int) bool {
		a, b := r.Trials[ids[i]], r.Trials[ids[j]]
		if current(a) != current(b) {
			return current(a)
		}
		if since(a) != since(b) {
			return since(a) < since(b)
		}
		return a.ID < b.ID
	})
	// A source with no successful progress yields the history seat for
	// the next rotation. Its last focus timestamp survives that rotation.
	priority := func(i int) float64 {
		t := r.Trials[i]
		if t.LastFocus > 0 && r.Through-t.LastFocus >= rotation && r.Through-t.LastFocus < 2*rotation && progress(t) == 0 {
			return 0
		}
		return out[i].Weight
	}
	best := ids[0]
	for _, i := range ids[1:] {
		a, b := r.Trials[i], r.Trials[best]
		pa, pb := progress(a), progress(b)
		if pa > pb || pa == pb && priority(i) > priority(best) {
			best = i
		}
	}
	out[best].Focused = true
	for _, i := range ids {
		if i != best {
			out[i].Focused = true
			break
		}
	}
}
