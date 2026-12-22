package qualityd

import "math"

type Mix struct{ Real, Active, Load int }

func defaultMix() *Mix { return &Mix{60, 30, 10} }
func (c *Config) fillMix() {
	for i := range c.Plans {
		if c.Plans[i].TrialPasses == 0 {
			c.Plans[i].TrialPasses = 3
		}
		if c.Plans[i].TrialMinutes == 0 {
			c.Plans[i].TrialMinutes = 5
		}
		if c.Plans[i].Mix == nil {
			c.Plans[i].Mix = defaultMix()
		}
		if c.Plans[i].WindowMinutes == 0 {
			c.Plans[i].WindowMinutes = 5
		}
	}
}

type Load struct{ Current, Capacity, Waiting int }

func (l *Load) busy() bool {
	return l != nil && (l.Waiting > 0 || l.Capacity > 0 && l.Current*10 >= l.Capacity*9)
}

type Timing struct {
	N           int
	First, Tail float64
}
type Evidence struct {
	AsOf int64
	// Cumulative counts for display. Scoring uses disjoint time bands and sources.
	Windows, Sources                         [4]int
	Minutes, Followups, Comparable           int
	Effective, Recent, SameModel, Confidence float64
	Limited, Interrupted, Failures           int
	Alert, Fault                             bool
	Metrics, Parts                           map[string]float64
}

type weighted struct{ sum, n float64 }

func (w *weighted) add(v, n float64) { w.sum += v * n; w.n += n }
func (w weighted) mean() float64 {
	if w.n == 0 {
		return 0
	}
	return w.sum / w.n
}

type evidenceBand struct {
	success, speed, cache                                       weighted
	first, tail                                                 [2]weighted
	sources                                                     [4]int
	same, general                                               float64
	slow, ok, fail, limited, interrupted, comparable, followups int
}

var relevance = [4]float64{1, .9, .75, .3}
var periods = [4]int{5, 30, 360, 1440}
var freshness = [4]float64{1, 1, .35, .1}

func (b *evidenceBand) add(v Live, age float64) {
	n := v.N + v.Failures
	if n == 0 {
		return
	}
	b.sources[v.Source] += n
	w := relevance[v.Source] * age
	if v.Source == 3 {
		b.general += w * float64(n)
		b.success.add(100*float64(v.N)/float64(n), w*float64(n))
		return
	}
	b.same += w * float64(n)
	b.ok += v.N
	b.fail += v.Failures
	b.slow += v.Slow
	b.limited += v.Limited
	b.interrupted += v.Interrupted
	b.success.add(100*float64(v.N)/float64(n), w*float64(n))
	if v.Input > 0 && v.Classified {
		b.cache.add(100*float64(v.Read)/float64(v.Input), w*float64(v.Input))
		b.followups += v.Followups
	}
	if v.SpeedN > 0 {
		b.speed.add(v.Speed, w*float64(v.SpeedN))
	}
	for i, t := range [2]Timing{v.Cold, v.Warm} {
		if t.N == 0 {
			continue
		}
		b.first[i].add(t.First, w*float64(t.N))
		b.tail[i].add(t.Tail, w*float64(t.N))
		b.comparable += t.N
	}
}
func (b evidenceBand) alert() bool {
	total := b.ok + b.fail
	return b.limited >= 2 || b.interrupted >= 2 || total >= 5 && (b.fail >= 2 && b.fail*5 >= total || b.ok >= 3 && b.slow*3 >= b.ok)
}

type history struct {
	exact   Summary
	bands   [4]evidenceBand
	general [4]evidenceBand
}

func (h *history) add(v Live, end int64, windows ...int) {
	exactMinutes := 30
	if len(windows) > 0 {
		exactMinutes = windows[0]
	}
	delta := end - v.Bucket
	if delta <= 0 || v.Source < 0 || v.Source >= len(relevance) {
		return
	}
	if delta <= int64(exactMinutes*60) && v.Source == 0 {
		h.exact.add(v)
	}
	for i, m := range periods {
		if delta <= int64(m*60) {
			if v.Source == 3 {
				h.general[i].add(v, freshness[i])
			} else {
				h.bands[i].add(v, freshness[i])
			}
			break
		}
	}
}
func (h *history) summarize(end int64, windows ...int) Evidence {
	e := Evidence{AsOf: end, Minutes: 30, Metrics: map[string]float64{}}
	var success, other, speed, cache weighted
	var first, tail [2]weighted
	if len(windows) > 0 {
		e.Minutes = windows[0]
	}
	for i, b := range h.bands {
		if i > 0 {
			e.Windows[i] = e.Windows[i-1]
		}
		g := h.general[i]
		e.Windows[i] += b.ok + b.fail + g.sources[3]
		if i == 0 {
			e.Alert = b.alert()
			e.Limited = b.limited
			e.Interrupted = b.interrupted
		}
		if len(windows) > 0 && periods[i] > windows[0] {
			continue
		}
		if i < 2 {
			e.Recent += b.same
		}
		// Stop extending the comparison once recent same-model traffic is sufficient.
		if len(windows) == 0 && i >= 2 && e.SameModel >= 20 {
			continue
		}
		if len(windows) == 0 && i >= 2 && b.same+g.general > 0 {
			e.Minutes = periods[i]
		}
		e.SameModel += b.same
		e.Failures += b.fail
		for j, n := range b.sources {
			e.Sources[j] += n
		}
		e.Sources[3] += g.sources[3]
		success.add(b.success.mean(), b.success.n)
		other.add(g.success.mean(), g.success.n)
		speed.add(b.speed.mean(), b.speed.n)
		cache.add(b.cache.mean(), b.cache.n)
		e.Followups += b.followups
		e.Comparable += b.comparable
		for j := range first {
			first[j].add(b.first[j].mean(), b.first[j].n)
			tail[j].add(b.tail[j].mean(), b.tail[j].n)
		}
	}
	// Other models may inform stability but cannot swamp the target model or create high confidence alone.
	success.add(other.mean(), min(other.n, max(3., success.n*.3)))
	e.Effective = success.n
	if success.n > 0 {
		e.Metrics["success"] = success.mean()
	}
	if cache.n > 0 {
		e.Metrics["cache"] = cache.mean()
	}
	if speed.n > 0 {
		e.Metrics["speed"] = speed.mean()
	}
	// Compare cold and warm requests separately so the account's cache mix doesn't decide its latency score.
	for k, pair := range map[string][2]weighted{"first": first, "tail": tail} {
		var v weighted
		for _, t := range pair {
			if t.n > 0 {
				v.add(t.mean(), 1)
			}
		}
		if v.n > 0 {
			e.Metrics[k] = v.mean()
		}
	}
	// Ranges and history reuse describe this group only. Cross-group extremes
	// are not comparable to the displayed measurements.
	if h.exact.Real.DurationN > 0 {
		e.Metrics["duration"] = h.exact.Real.Duration
	}
	h.exact.Real.addStability(e.Metrics)
	e.Confidence = min(1., e.Effective/20)
	if e.Comparable == 0 && e.Followups == 0 && e.Metrics["success"] > 0 {
		e.Confidence *= .5
	}
	return e
}
func roundScore(v float64) float64 { return math.Round(v*10) / 10 }
func mixGrades(r *Row, p Plan, s Scheme, last *Result) {
	m := p.Mix
	if m == nil {
		m = defaultMix()
	}
	if p.PassiveOnly {
		m = &Mix{Real: 100}
		last = nil
	}
	e := r.Evidence
	var active Grade
	if !p.PassiveOnly {
		if r.ActiveSamples > 0 {
			active = s.Grade(p, r.ActiveMetrics)
		} else if last != nil {
			active = s.Grade(p, last.Data)
		}
	}
	if last != nil && last.Candy == "wrong" && p.Candy == "exclude" {
		active.Excluded, active.Reason = true, "candy"
	}
	live := s.realGrade(e.Metrics)
	r.Evidence.Parts = live.Parts
	r.Active, r.ActiveKnown = active.Score, active.Known
	r.RealScore, r.RealKnown = live.Score, live.Known
	r.Grade = active
	r.Score, r.Coverage, r.Reliability = 0, 0, 0
	r.Known = false
	r.Provisional = false
	r.Shares = [3]float64{}
	r.LoadScore = 0
	// Gates require enough comparable evidence. A load reading is never proof of quality.
	if m.Active == 0 && r.Reason != "candy" {
		r.Excluded = false
		r.Reason = ""
	}
	// Repeated upstream failures can prevent other measurements entirely.
	success, measured := e.Metrics["success"]
	repeated := measured && e.SameModel >= 5 && e.Failures >= 2 && success <= 80
	r.Evidence.Fault = repeated || e.SameModel >= 20 && live.Excluded
	if m.Real > 0 && r.Evidence.Fault && !r.Excluded {
		r.Excluded, r.Reason = true, live.Reason
		if repeated {
			r.Reason = "success"
		}
	}
	if active.Known {
		r.Shares[1] = float64(m.Active) * active.Coverage
	}
	if live.Known {
		r.Shares[0] = float64(m.Real) * e.Confidence * live.Coverage
	}
	if l := r.Load; l != nil && l.Capacity > 0 {
		used := min(1., float64(l.Current)/float64(l.Capacity))
		r.LoadScore = roundScore(max(0., 100-80*used*used-20*float64(l.Waiting)-10*float64(e.Limited+e.Interrupted)))
		r.Shares[2] = float64(m.Load) * (r.Shares[0] + r.Shares[1]) / float64(100-m.Load)
	}
	if r.Shares[0]+r.Shares[1] == 0 {
		r.Shares = [3]float64{}
		return
	}
	total := r.Shares[0] + r.Shares[1] + r.Shares[2]
	r.Score = roundScore((r.RealScore*r.Shares[0] + r.Active*r.Shares[1] + r.LoadScore*r.Shares[2]) / total)
	r.Known = true
	// Weight confidence independently of load. Missing sources cannot inflate a score's certainty.
	weight := r.Shares[0] + r.Shares[1]
	// Count each applicable metric's weight once, before sample confidence.
	available := 0
	if live.Known {
		available += m.Real
	}
	if active.Known {
		available += m.Active
	}
	r.Coverage = (live.Coverage*float64(m.Real) + active.Coverage*float64(m.Active)) / float64(available)
	r.Reliability = min(1., weight/float64(m.Real+m.Active))
	activeReady := r.Shares[1] > 0 && active.Coverage >= .5
	realReady := r.Shares[0] > 0 && live.Coverage >= .5 && e.SameModel >= 5
	r.Provisional = !activeReady && !realReady && !(m.Real > 0 && r.Evidence.Fault)
	for i := range r.Shares {
		r.Shares[i] = roundScore(100 * r.Shares[i] / total)
	}
}
