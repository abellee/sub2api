package qualityd

// One complete time window across the group, independent of each source's
// probe interval, trial cursor and last 20 valid rounds.
type GroupTraffic struct {
	Through                   int64
	Samples, FirstSamples     int
	Rate, FirstMS             float64
	SourceSamples             int
	SourceRate, SourceFirstMS float64
	AccountFirstMS            map[int64]float64 `json:",omitempty"`
}

const fastTrialSamples = 5

func (p MonitorPlan) groupTrafficEnabled() bool {
	return p.GroupCacheMin > 0 || p.GroupFirstMaxSeconds > 0
}

// Unconfigured metrics keep their own rules. A group miss must not penalize
// a source that improves the average. No data cannot prove recovery.
type groupImpact int

const (
	impactUnknown groupImpact = iota
	applyLimit
	allowTraffic
)

func (m *MonitorRow) cacheImpact() groupImpact {
	g, limit := m.GroupTraffic, m.Plan.GroupCacheMin
	switch {
	case limit == 0:
		return applyLimit
	case g == nil || g.Samples == 0:
		return impactUnknown
	case g.Rate >= limit || g.SourceRate > g.Rate:
		return allowTraffic
	case g.SourceSamples == 0:
		return impactUnknown
	default:
		return applyLimit
	}
}

func (m *MonitorRow) firstImpact(account int64) groupImpact {
	g, limit := m.GroupTraffic, m.Plan.GroupFirstMaxSeconds
	if limit == 0 {
		return applyLimit
	}
	if g == nil || g.FirstSamples == 0 {
		return impactUnknown
	}
	ms := g.SourceFirstMS
	if account != 0 {
		ms = g.AccountFirstMS[account]
	}
	switch {
	case g.FirstMS <= limit*1000 || ms > 0 && ms < g.FirstMS:
		return allowTraffic
	case ms == 0:
		return impactUnknown
	default:
		return applyLimit
	}
}
