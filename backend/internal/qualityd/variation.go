package qualityd

// SampleRange preserves extremes across observation buckets. Only probe
// results have round numbers. Zero is a valid cache measurement.
type SampleRange struct {
	N                  int
	Min, Max           float64
	MinRound, MaxRound int `json:",omitempty"`
}

func (s *SampleRange) merge(v SampleRange) {
	if v.N == 0 {
		return
	}
	if s.N == 0 || v.Min < s.Min {
		s.Min, s.MinRound = v.Min, v.MinRound
	}
	if s.N == 0 || v.Max > s.Max {
		s.Max, s.MaxRound = v.Max, v.MaxRound
	}
	s.N += v.N
}

func (s *SampleRange) add(value float64, round int) {
	s.merge(SampleRange{N: 1, Min: value, Max: value, MinRound: round, MaxRound: round})
}

type Variation struct {
	First, Visible, Cache, Reuse, Speed SampleRange
}

func (v *Variation) merge(other *Variation) {
	v.First.merge(other.First)
	v.Visible.merge(other.Visible)
	v.Cache.merge(other.Cache)
	v.Reuse.merge(other.Reuse)
	v.Speed.merge(other.Speed)
}

func (s SampleRange) spread(data map[string]float64, key string) {
	if s.N >= 2 {
		data[key] = s.Max - s.Min
	}
}

func (v *Variation) addMetrics(data map[string]float64) {
	if v == nil {
		return
	}
	v.First.spread(data, "firstSpread")
	v.Visible.spread(data, "visibleSpread")
	v.Cache.spread(data, "cacheSpread")
	v.Reuse.spread(data, "reuseSpread")
	v.Speed.spread(data, "speedSpread")
	if v.Reuse.N > 0 {
		data["minReuse"] = v.Reuse.Min
	}
}

func (v Live) addStability(data map[string]float64) {
	if v.ReuseSamples > 0 {
		data["reuse"] = v.ReuseSum / float64(v.ReuseSamples)
	}
	v.Variation.addMetrics(data)
}

func (r *Result) measureVariation(rounds int) {
	if len(r.Turns) == 0 {
		return
	}
	v := &Variation{}
	r.Variation = v
	var sum, hits, inputs float64
	for i := range r.Turns {
		t := &r.Turns[i]
		if t.Error != "" {
			continue
		}
		round := i + 1
		if t.First > 0 {
			v.First.add(float64(t.First), round)
		}
		if t.Visible > 0 {
			v.Visible.add(float64(t.Visible), round)
		}
		if t.Rate > 0 {
			v.Speed.add(t.Rate, round)
		}
		// The initial prompt populates the cache. Only compare follow-ups.
		if i == 0 || t.Input <= 0 || t.Read < 0 || t.Read > t.Input {
			continue
		}
		hits += float64(t.Read)
		inputs += float64(t.Input)
		v.Cache.add(100*float64(t.Read)/float64(t.Input), round)
		prev := r.Turns[i-1]
		if prev.Error != "" || prev.Input <= 0 || t.Input < prev.Input {
			continue
		}
		rate := 100 * float64(min(t.Read, prev.Input)) / float64(prev.Input)
		t.Reuse = &rate
		v.Reuse.add(rate, round)
		sum += rate
		if round == rounds {
			r.Data["keep"] = rate
		}
	}
	if inputs > 0 {
		r.Data["cache"] = 100 * hits / inputs
	}
	v.addMetrics(r.Data)
	if v.Reuse.N > 0 {
		r.MinReuse = &v.Reuse.Min
		r.ReuseSamples = v.Reuse.N
		r.Data["reuse"] = sum / float64(v.Reuse.N)
	}
}
