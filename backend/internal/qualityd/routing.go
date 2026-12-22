package qualityd

import (
	"errors"
	"math"
	"reflect"
	"strconv"
)

// Channel aggregation runs every one or five minutes. Allow one extra minute to finish.
const ChannelMaxLag = 6 * 60

// Each measurement represents one complete minute for the whole channel group.
// Match combines the readings within that minute or prioritizes individual rules.
type RoutingPolicy struct {
	Match                     string // Empty or priority keeps the original ordered rules.
	InterveneOnPass           bool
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
	Combined   *RoutingCount `json:",omitempty"`
}

type RoutingDecision struct {
	RoutingWindow
	Intervene bool
	Priority  int // 1-based. Zero for a combined result or a pending decision.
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
	switch p.Match {
	case "", "priority", "all", "any":
	default:
		return errors.New("请选择按优先级、全部达标或任一达标")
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

// A shared group policy replaces only the thresholds. Account scoring,
// plan participation and boost remain local to the model and protocol.
func (c Config) routingPolicy(p Plan) (string, *RoutingPolicy) {
	if shared := c.GroupRouting[p.Group]; shared != nil {
		return "group/" + strconv.FormatInt(p.Group, 10), shared
	}
	return p.Key(), p.Routing
}

type RoutingScope struct {
	Group  int64
	Policy *RoutingPolicy
}

func (c Config) RoutingScopes() map[string]RoutingScope {
	out := map[string]RoutingScope{}
	if c.PauseRouting {
		return nil
	}
	for _, p := range c.Plans {
		if !p.RoutingEnabled() {
			continue
		}
		key, policy := c.routingPolicy(p)
		if policy != nil && policy.Enabled {
			out[key] = RoutingScope{p.Group, policy}
		}
	}
	return out
}

// Scan backwards. A gap or a change of outcome ends a consecutive run.
// The most recent actual reading is still useful in the detail view.
type routingTally struct {
	count   *RoutingCount
	stopped bool
}

func (t *routingTally) add(at int64, value float64, known, pass, consecutive bool) {
	c := t.count
	if !known {
		if consecutive {
			t.stopped = true
		}
		return
	}
	if c.Last == nil {
		c.Last = new(value)
		c.At = at
	}
	if t.stopped {
		return
	}
	if consecutive && (pass && c.Failures > 0 || !pass && c.Passes > 0) {
		t.stopped = true
		return
	}
	if pass {
		c.Passes++
	} else {
		c.Failures++
	}
}

func (p RoutingPolicy) combined() bool { return p.Match == "all" || p.Match == "any" }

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
	tallies := make([]routingTally, len(p.Rules))
	lower := make([]bool, len(p.Rules))
	for i, r := range p.Rules {
		tallies[i].count = &result.Counts[i]
		lower[i], _, _ = metricRange(r.Metric)
	}
	var joint routingTally
	if p.combined() {
		result.Combined = &RoutingCount{}
		joint.count = result.Combined
	}
	for at := end - 60; at >= start; at -= 60 {
		passed, failed := 0, 0
		for i, r := range p.Rules {
			value, ok := minutes[at][r.Metric]
			pass := value >= *r.Threshold
			if lower[i] {
				pass = value <= *r.Threshold
			}
			tallies[i].add(at, value, ok, pass, p.Consecutive)
			if ok {
				if pass {
					passed++
				} else {
					failed++
				}
			}
		}
		if result.Combined != nil {
			// Unknown metrics cannot complete an AND or disprove an OR.
			pass, fail := passed == len(p.Rules), failed > 0
			if p.Match == "any" {
				pass, fail = passed > 0, failed == len(p.Rules)
			}
			var value float64
			if pass {
				value = 1
			}
			joint.add(at, value, pass || fail, pass, p.Consecutive)
		}
	}
	return result
}

func (p RoutingPolicy) decide(w RoutingWindow, previous RoutingDecision, end int64) RoutingDecision {
	d := RoutingDecision{Reason: "unavailable"}
	if w.End == 0 || w.End > end || end-w.End > ChannelMaxLag || len(w.Counts) != len(p.Rules) || p.combined() != (w.Combined != nil) {
		return d
	}
	d.RoutingWindow = w
	d.Reason = "empty"
	counts := w.Counts
	if w.Combined != nil {
		counts = []RoutingCount{*w.Combined}
	}
	for i, c := range counts {
		if c.Passes >= p.Passes || c.Failures >= p.Failures {
			if w.Combined == nil {
				d.Priority = i + 1
			}
			if c.Passes >= p.Passes {
				d.Reason, d.Intervene = "pass", p.InterveneOnPass
			} else {
				d.Reason, d.Intervene = "fail", !p.InterveneOnPass
			}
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
	for key, scope := range c.RoutingScopes() {
		decisions[key] = scope.Policy.decide(b.Routing[key], previous[key], end)
	}
	return decisions
}

func (c Config) retainRouting(old Config, prev RoutingDecisions) RoutingDecisions {
	next := RoutingDecisions{}
	prior := old.RoutingScopes()
	for key, scope := range c.RoutingScopes() {
		if d, exists := prev[key]; exists && reflect.DeepEqual(scope.Policy, prior[key].Policy) {
			next[key] = d
		}
	}
	return next
}

func (c Config) routes(p Plan, d RoutingDecisions) bool {
	if c.PauseRouting || !p.RoutingEnabled() {
		return false
	}
	key, policy := c.routingPolicy(p)
	return policy == nil || !policy.Enabled || d[key].Intervene
}
