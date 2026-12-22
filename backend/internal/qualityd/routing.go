package qualityd

import (
	"errors"
	"math"
	"reflect"
)

// Channel aggregation runs every one or five minutes. Allow one extra minute to finish.
const ChannelMaxLag = 6 * 60

// Rules are ordered by priority. Each measurement represents one complete
// minute for the whole channel group, independent of the scoring window.
type RoutingPolicy struct {
	Enabled                   bool
	Minutes, Passes, Failures int
	Consecutive               bool
	Fixed                     bool
	Rules                     []RoutingRule
}

type RoutingRule struct {
	Metric    string
	Threshold *float64
}

type RoutingCount struct {
	Passes, Failures int
	Last             *float64
	At               int64
}

type RoutingWindow struct {
	Start, End int64
	Counts     []RoutingCount
}

type RoutingDecision struct {
	RoutingWindow
	Intervene bool
	Priority  int // 1-based. Zero means there was no decisive rule.
	Reason    string
}

type RoutingDecisions map[string]RoutingDecision

// Percentages use 0–100, latency uses seconds, throughput uses the channel's units.
func metricRange(key string) (lower bool, upper float64, ok bool) {
	switch key {
	case "health", "cache", "syncCache", "streamCache", "success":
		return false, 100, true
	case "error":
		return true, 100, true
	case "first", "firstAvg", "firstP90", "firstP95", "duration", "durationAvg", "durationP90", "durationP95":
		return true, math.MaxFloat64, true
	case "rpm", "tpm", "tps":
		return false, math.MaxFloat64, true
	default:
		return false, 0, false
	}
}

func (p *RoutingPolicy) validate() error {
	if p == nil || !p.Enabled {
		return nil
	}
	if p.Minutes < 1 || p.Minutes > 1440 || p.Passes < 1 || p.Failures < 1 || max(p.Passes, p.Failures) > p.Minutes {
		return errors.New("调度判断窗口为 1～1440 分钟，达标和不达标次数均须在 1 到窗口分钟数之间")
	}
	if len(p.Rules) == 0 {
		return errors.New("请至少添加一个渠道状态指标")
	}
	seen := map[string]bool{}
	for _, r := range p.Rules {
		_, limit, ok := metricRange(r.Metric)
		if !ok || seen[r.Metric] {
			return errors.New("请选择有效且不重复的渠道状态指标")
		}
		if r.Threshold == nil || *r.Threshold < 0 || *r.Threshold > limit {
			return errors.New("调度阈值须为非负数，百分比和健康分不能超过 100")
		}
		seen[r.Metric] = true
	}
	return nil
}

func (p Plan) RoutingEnabled() bool { return p.Enabled && p.Route && p.Boost > 0 }
func (p Plan) ConditionalRouting() bool {
	return p.RoutingEnabled() && p.Routing != nil && p.Routing.Enabled
}

// Recount from the minute series on each refresh. Duplicate syncs never add
// votes, and a late correction replaces a prior reading for the same minute.
func (p RoutingPolicy) Count(end int64, minutes map[int64]map[string]float64) RoutingWindow {
	span := int64(p.Minutes) * 60
	start := end - span
	if p.Fixed {
		// Include the last complete minute in its own Beijing-time interval.
		const offset = 8 * 3600
		start = (end-1+offset)/span*span - offset
	}
	result := RoutingWindow{Start: start, End: end, Counts: make([]RoutingCount, len(p.Rules))}
	for i, r := range p.Rules {
		c := &result.Counts[i]
		lower, _, _ := metricRange(r.Metric)
		interrupted := false
		for at := end - 60; at >= start; at -= 60 {
			v, ok := minutes[at][r.Metric]
			if !ok {
				interrupted = p.Consecutive
				continue
			}
			if c.Last == nil {
				c.Last = &v
				c.At = at
			}
			if interrupted {
				break
			}
			pass := v >= *r.Threshold
			if lower {
				pass = v <= *r.Threshold
			}
			if p.Consecutive && (pass && c.Failures > 0 || !pass && c.Passes > 0) {
				break
			}
			if pass {
				c.Passes++
			} else {
				c.Failures++
			}
		}
	}
	return result
}

func (p RoutingPolicy) decide(w RoutingWindow, previous RoutingDecision, end int64) RoutingDecision {
	d := RoutingDecision{Reason: "unavailable"}
	if w.End == 0 || w.End > end || end-w.End > ChannelMaxLag || len(w.Counts) != len(p.Rules) {
		return d
	}
	d.RoutingWindow = w
	d.Reason = "empty"
	for i, c := range w.Counts {
		if c.Passes >= p.Passes {
			d.Priority, d.Reason = i+1, "pass"
			return d
		}
		if c.Failures >= p.Failures {
			d.Priority, d.Reason, d.Intervene = i+1, "fail", true
			return d
		}
		if c.Last != nil {
			d.Reason = "pending"
		}
	}
	if d.Reason == "pending" && previous.End <= w.End && w.End-previous.End <= ChannelMaxLag {
		d.Intervene = previous.Intervene
	}
	return d
}

func (c Config) routingDecisions(b Batch, end int64, previous RoutingDecisions) RoutingDecisions {
	decisions := RoutingDecisions{}
	if c.PauseRouting {
		return decisions
	}
	for _, p := range c.Plans {
		if p.ConditionalRouting() {
			key := p.Key()
			decisions[key] = p.Routing.decide(b.Routing[key], previous[key], end)
		}
	}
	return decisions
}

func (c Config) retainRouting(old Config, prev RoutingDecisions) RoutingDecisions {
	next := RoutingDecisions{}
	if c.PauseRouting {
		return next
	}
	for _, p := range c.Plans {
		prior, ok := old.Find(p.Key())
		if ok && p.ConditionalRouting() && prior.ConditionalRouting() && reflect.DeepEqual(p.Routing, prior.Routing) {
			if d, exists := prev[p.Key()]; exists {
				next[p.Key()] = d
			}
		}
	}
	return next
}

func (c Config) routes(p Plan, d RoutingDecisions) bool {
	return !c.PauseRouting && p.RoutingEnabled() && (p.Routing == nil || !p.Routing.Enabled || d[p.Key()].Intervene)
}
