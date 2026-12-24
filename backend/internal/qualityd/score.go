package qualityd

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

var legacyMetrics = []string{"first", "tail", "cache", "keep", "success", "speed", "candy", "dubias", "inflation"}
var probeMetrics = slices.Concat(legacyMetrics, []string{"duration", "reuse", "minReuse", "firstSpread", "visibleSpread", "cacheSpread", "reuseSpread", "speedSpread"})
var Metrics = probeMetrics

// Lower spread is better. Percentage differences are measured in percentage points.
var stabilityBounds = map[string][2]float64{
	"firstSpread": {0, 10000}, "visibleSpread": {0, 10000},
	"cacheSpread": {0, 30}, "reuseSpread": {0, 30}, "speedSpread": {0, 50},
	"minReuse": {95, 20}, "reuse": {95, 20},
}

type Scheme struct {
	Name           string
	Weights, Gates map[string]float64
	Bounds         map[string][2]float64
	Disabled       []string
}
type Plan struct {
	Routing                                                         *RoutingPolicy `json:",omitempty"`
	TrialPasses, TrialMinutes                                       int
	PassiveOnly                                                     bool
	Dubias                                                          bool `json:",omitempty"`
	Mix                                                             *Mix // nil on plans saved before three-source scoring
	Group                                                           int64
	Model, Protocol, Scheme, Candy, Effort                          string
	Enabled, Route, Adaptive, ExcludeLow                            bool
	Accounts                                                        []int64
	Min, Max, Streak, Factor, Recovery, Rounds, Tokens, Delay, Hold int
	WindowMinutes                                                   int
	Pass, High, Boost                                               float64
	DailyLimit                                                      int
	Prices                                                          [3]float64
	Budget                                                          float64
}
type Digest struct {
	Enabled                      bool
	Hour, Days, Minimum          int
	Groups                       []int64
	Webhook, AIModel             string
	AI                           bool
	SlowMS, LowCache, LowSuccess float64
}
type Config struct {
	Monitors     []MonitorPlan            `json:",omitempty"`
	GroupRouting map[int64]*RoutingPolicy `json:",omitempty"`
	PauseRouting bool
	Revision     int64
	Plans        []Plan
	Schemes      []Scheme
	Digest       Digest
}
type Point struct {
	Group, Account  int64
	Model, Protocol string
}
type Target struct {
	Point
	Name string
}
type Job struct {
	Target
	Plan       Plan
	ID         string
	Revision   int64
	Recovering bool
}
type Turn struct {
	transient                                                            bool     // Only used by the running probe.
	Reuse                                                                *float64 `json:",omitempty"`
	First, Visible, Duration, Input, Read, Output, Reasoning, TextTokens int
	Error, Owner                                                         string
	Rate                                                                 float64
	HasUsage                                                             bool
}
type Result struct {
	Admission, AdmissionNote string     `json:",omitempty"`
	Variation                *Variation `json:",omitempty"`
	ReuseSamples             int        `json:",omitempty"`
	MinReuse                 *float64   `json:",omitempty"`
	Target
	ID                         string
	At                         int64
	Data                       map[string]float64
	Turns                      []Turn
	Candy, Error, Owner        string
	Calls, Input, Read, Output int
	Cost                       float64
	Unpriced                   bool
	Dubias                     *DubiasResult `json:",omitempty"`
	Scheme                     string
	Revision                   int64
	Grade
}
type Grade struct {
	Coverage        float64 // Fraction of enabled metric weight that was measured.
	Reliability     float64 // Confidence used by completed-window routing.
	Score           float64
	Known, Excluded bool
	Reason          string
	Parts           map[string]float64
}
type Live struct {
	Duration             float64
	DurationN            int
	Variation            *Variation `json:",omitempty"`
	ReuseSamples         int
	ReuseSum             float64 // Sum of per-followup percentages, independent of input growth.
	Source               int     // 0 exact, 1 other group, 2 other protocol, 3 stability only
	Limited, Interrupted int
	Speed                float64
	SpeedN, Followups    int
	// Only comparable prompts contribute latency to the score. Keep unfiltered latency for display.
	Cold, Warm Timing
	Classified bool
	Point
	Bucket                                                             int64
	N, Failures, Client, Platform, Unknown, Slow, Input, Read, Retries int
	First, Tail                                                        float64
}
type Row struct {
	ObserveOnly    bool            `json:",omitempty"`
	Trial          *Trial          `json:",omitempty"`
	Recommendation *Recommendation `json:",omitempty"`
	PassiveOnly    bool
	Evidence       Evidence
	Load           *Load
	Shares         [3]float64
	LoadScore      float64
	Inactive       bool
	Target
	Last          *Result
	Real          Live
	ActiveMetrics map[string]float64
	ActiveSamples int
	WindowStart   int64
	Reference     *Grade
	Grade
	Provisional            bool // Visible for comparison, insufficient evidence for routing.
	Active, RealScore      float64
	RealKnown, ActiveKnown bool
	Next                   int64
	Interval, Hits         int
	Running, Routed        bool
	Notice                 string
}
type Rank struct {
	Point
	Score, Boost float64
	Excluded     bool
	Until        int64
}
type Sample struct {
	Point
	At                                      int64
	Score, Active, Real                     float64
	Known, ActiveKnown, RealKnown, Excluded bool
	ActiveSamples                           int
}
type Batch struct {
	Routing     map[string]RoutingWindow `json:",omitempty"`
	ObserveOnly []Point
	Running     []Point // Probes still running on the gateway.
	References  []Live
	Loads       map[int64]Load
	Collected   int64 // 30-second observation cutoff and the end of the refresh window.
	Targets     []Target
	Live        []Live
	Revision    int64
	Slots       int
}
type Update struct {
	Jobs  []Job
	Ranks []Rank
}

func (p Plan) Key() string    { return fmt.Sprintf("%d/%s/%s", p.Group, p.Protocol, p.Model) }
func (p Point) Key() string   { return Plan{Group: p.Group, Model: p.Model, Protocol: p.Protocol}.Key() }
func (p Point) IDKey() string { return fmt.Sprintf("%s/%d", p.Key(), p.Account) }
func (c Config) Find(key string) (Plan, bool) {
	for _, v := range c.Plans {
		if v.Key() == key {
			return v, true
		}
	}
	return Plan{}, false
}
func (c Config) Scheme(name string) Scheme {
	for _, s := range c.Schemes {
		if s.Name == name {
			return s
		}
	}
	return Scheme{}
}
func DefaultPlan() Plan {
	return Plan{TrialPasses: 3, TrialMinutes: 5, Mix: defaultMix(), Protocol: "responses", Scheme: "综合均衡", Candy: "off", Min: 30, Max: 240, Streak: 3, Factor: 2, Recovery: 30, Rounds: 3, Tokens: 8192, Delay: 10, Hold: 120, WindowMinutes: 5, Pass: 70, High: 90, Boost: 4, DailyLimit: 300, Adaptive: true}
}
func legacyDefaults() Config {
	c := Config{Digest: Digest{Enabled: true, Hour: 8, Days: 180, Minimum: 10, SlowMS: 15000, LowCache: 70, LowSuccess: 95}}
	names := []string{"综合均衡", "首字优先", "缓存优先", "稳定优先", "质量优先", "新账号筛选"}
	weights := [][9]float64{{20, 10, 15, 10, 20, 5, 10, 5, 5}, {40, 20, 10, 5, 15, 5, 0, 0, 5}, {10, 5, 30, 25, 15, 5, 5, 0, 5}, {15, 15, 10, 10, 35, 5, 5, 0, 5}, {10, 5, 10, 5, 15, 5, 25, 15, 10}, {15, 10, 10, 10, 15, 5, 15, 10, 10}}
	for i, n := range names {
		s := Scheme{Name: n, Weights: map[string]float64{}, Gates: map[string]float64{}, Bounds: map[string][2]float64{"first": {2000, 60000}, "tail": {5000, 90000}, "cache": {95, 20}, "keep": {95, 20}, "success": {100, 70}, "speed": {80, 5}, "candy": {100, 0}, "dubias": {100, 0}, "inflation": {1, 2}}}
		for j, k := range legacyMetrics {
			s.Weights[k] = weights[i][j]
		}
		c.Schemes = append(c.Schemes, s)
	}
	return c
}
func stabilityDefaults() Config {
	c := legacyDefaults()
	for _, s := range c.Schemes {
		for k, w := range s.Weights {
			s.Weights[k] = w * .8
		}
		for k, bounds := range stabilityBounds {
			s.Bounds[k] = bounds
			s.Weights[k] = 3
		}
		s.Weights["reuse"] = 2
	}
	return c
}

var durationBounds = [2]float64{10000, 120000}

func Defaults() Config {
	c := stabilityDefaults()
	for _, s := range c.Schemes {
		s.Bounds["duration"] = durationBounds
		s.Weights["duration"] = s.Weights["tail"] / 2
		s.Weights["tail"] /= 2
	}
	return c
}

// Upgrade unchanged presets only. Existing custom schemes retain their weights and gates.
func (c *Config) upgradeSchemes() {
	old, previous, current := legacyDefaults(), stabilityDefaults(), Defaults()
	for i := range c.Schemes {
		s := &c.Schemes[i]
		// Carry the configured weight and gate over, never the old measurement.
		if bounds, ok := s.Bounds["fingerprint"]; ok {
			s.Bounds["dubias"] = bounds
			delete(s.Bounds, "fingerprint")
			for _, values := range []map[string]float64{s.Weights, s.Gates} {
				if v, exists := values["fingerprint"]; exists {
					values["dubias"] = v
					delete(values, "fingerprint")
				}
			}
			for i, key := range s.Disabled {
				if key == "fingerprint" {
					s.Disabled[i] = "dubias"
				}
			}
		}
		preset := old.Scheme(s.Name)
		if v := previous.Scheme(s.Name); v.Name != "" && maps.Equal(s.Weights, v.Weights) && maps.Equal(s.Bounds, v.Bounds) {
			preset = v
		}
		if preset.Name != "" && len(s.Disabled) == 0 && maps.Equal(s.Weights, preset.Weights) && maps.Equal(s.Bounds, preset.Bounds) {
			hasGate := false
			for _, value := range s.Gates {
				hasGate = hasGate || value != 0
			}
			if !hasGate {
				*s = current.Scheme(s.Name)
				continue
			}
		}
		if s.Weights == nil {
			s.Weights = map[string]float64{}
		}
		if _, ok := s.Bounds["duration"]; !ok {
			s.Bounds["duration"] = durationBounds
			s.Weights["duration"] = 0
		}
		for k, bounds := range stabilityBounds {
			if _, ok := s.Bounds[k]; !ok {
				s.Bounds[k] = bounds
				s.Weights[k] = 0
			}
		}
	}
}

func (p Plan) Validate() error {
	if err := p.Routing.validate(); err != nil {
		return err
	}
	if m := p.Mix; !p.PassiveOnly && m != nil && (m.Real < 0 || m.Active < 0 || m.Load < 0 || m.Real > 100 || m.Active > 100 || m.Load >= 100 || m.Real+m.Active+m.Load != 100) {
		return errors.New("真实、主动和负载权重合计应为 100%，负载不能单独评分")
	}
	if p.Group < 0 || strings.TrimSpace(p.Model) == "" || len(p.Model) > 160 || !slices.Contains([]string{"responses", "chat"}, p.Protocol) || !slices.Contains([]string{"off", "ignore", "score", "exclude"}, p.Candy) {
		return errors.New("请检查分组、模型、接口和糖果策略")
	}
	if p.Min < 0 || p.Min > 10080 || !slices.Contains([]int{5, 30, 360, 1440}, p.WindowMinutes) {
		return errors.New("评分窗口无效")
	}
	if p.PassiveOnly {
		if p.Pass < 0 || p.Pass > 100 || p.Boost < 0 || p.Boost > 20 || p.Tokens < 256 || p.Tokens > 131072 {
			return errors.New("请检查最低分、输入长度和调度权重")
		}
		return nil
	}
	if p.TrialPasses < 0 || p.TrialPasses > 100 || p.TrialMinutes < 0 || p.TrialMinutes > 1440 {
		return errors.New("转正次数应为 1～100，重点监测间隔应为 1～1440 分钟")
	}
	if p.Max < max(1, p.Min) || p.Max > 10080 || p.Factor < 2 || p.Factor > 10 || p.Streak < 1 || p.Recovery < 1 || p.Recovery > 10080 || p.Pass < 0 || p.Pass > 100 || p.High < 0 || p.High > 100 || p.Boost < 0 || p.Boost > 20 {
		return errors.New("请检查间隔、高分条件和调度权重")
	}
	switch {
	case p.Rounds < 1:
		return errors.New("对话轮次应为正整数")
	case p.Tokens < 256 || p.Tokens > 131072:
		return errors.New("前缀长度应为 256～131072 个 token")
	case p.Delay < 0 || p.Delay > 300:
		return errors.New("轮间等待应为 0～300 秒")
	case p.Hold < 0 || p.Hold > 600:
		return errors.New("末轮等待应为 0～600 秒")
	case p.DailyLimit < 1:
		return errors.New("每日调用上限至少为 1 次")
	case p.Budget < 0 || slices.Min(p.Prices[:]) < 0:
		return errors.New("预算和采购价不能为负数")
	case p.Budget > 0 && (p.Prices[0] <= 0 || p.Prices[2] <= 0 || p.Prices[0] < p.Prices[1]):
		return errors.New("设置预算时，输入和输出价须大于 0，缓存读取价不能高于输入价")
	}
	return nil
}
func (c Config) Validate() error {
	if err := validateMonitors(c.Monitors); err != nil {
		return err
	}
	if len(c.Schemes) == 0 {
		return errors.New("至少保留一个评分方案")
	}
	seen := map[string]bool{}
	for _, s := range c.Schemes {
		if strings.TrimSpace(s.Name) == "" || seen[s.Name] {
			return errors.New("方案名称为空或重复")
		}
		seen[s.Name] = true
		sum := 0.
		for _, k := range Metrics {
			b := s.Bounds[k]
			w := s.Weights[k]
			lower := k == "duration" || k == "first" || k == "tail" || k == "inflation" || strings.HasSuffix(k, "Spread")
			if b[0] == b[1] || lower != (b[0] < b[1]) || w < 0 || s.Gates[k] < 0 || s.Gates[k] > 100 {
				return errors.New("请检查评分区间、权重或单项最低分")
			}
			if !slices.Contains(s.Disabled, k) {
				sum += w
			}
		}
		if math.Abs(sum-100) > 0.001 {
			return fmt.Errorf("%s 启用项权重合计应为 100", s.Name)
		}
	}
	groups := map[int64]bool{}
	keys := map[string]bool{}
	for _, p := range c.Plans {
		if p.Group == 0 || keys[p.Key()] || !seen[p.Scheme] {
			return errors.New("请检查分组、重复计划或评分方案")
		}
		keys[p.Key()] = true
		groups[p.Group] = true
		if err := p.Validate(); err != nil {
			return err
		}
	}
	for id, policy := range c.GroupRouting {
		if id <= 0 || policy == nil || !groups[id] {
			return errors.New("分组调度策略需要对应的分组计划")
		}
		if err := policy.validate(); err != nil {
			return fmt.Errorf("分组 #%d 的调度策略无效，%w", id, err)
		}
	}
	d := c.Digest
	if d.Hour < 0 || d.Hour > 23 || d.Days < 1 || d.Days > 730 || d.Minimum < 1 || d.SlowMS <= 0 || d.LowCache < 0 || d.LowCache > 100 || d.LowSuccess < 0 || d.LowSuccess > 100 {
		return errors.New("日报设置无效")
	}
	return nil
}
func (s Scheme) Grade(p Plan, data map[string]float64) Grade {
	return s.grade(p, data, probeMetrics)
}

// Real traffic cannot measure probe-only checks such as Dubias.
var realMetrics = []string{"duration", "first", "tail", "cache", "success", "speed", "reuse", "minReuse",
	"firstSpread", "cacheSpread", "reuseSpread", "speedSpread"}

func (s Scheme) realGrade(data map[string]float64) Grade {
	return s.grade(Plan{}, data, realMetrics)
}

func (s Scheme) grade(p Plan, data map[string]float64, metrics []string) Grade {
	g := Grade{Parts: map[string]float64{}}
	if len(data) == 0 {
		return g
	}
	sum, measured := 0., 0.
	if v, ok := data["candy"]; ok && p.Candy == "exclude" && v == 0 {
		g.Excluded = true
		g.Reason = "candy"
	}
	for _, k := range metrics {
		if k == "dubias" && !p.Dubias {
			continue
		}
		if slices.Contains(s.Disabled, k) || k == "candy" && (p.Candy == "ignore" || p.Candy == "off") {
			continue
		}
		weight := s.Weights[k]
		sum += weight
		v, ok := data[k]
		if !ok {
			continue
		}
		measured += weight
		b := s.Bounds[k]
		score := min(100., max(0., 100*(v-b[1])/(b[0]-b[1])))
		g.Parts[k] = score
		if !g.Excluded && score < s.Gates[k] {
			g.Excluded = true
			g.Reason = k
		}
		g.Score += score * weight
	}
	if measured > 0 {
		g.Coverage = measured / sum
		g.Reliability = g.Coverage
		g.Score = roundScore(g.Score / measured)
		g.Known = true
	}
	return g
}
func (v Live) Data() map[string]float64 {
	m := map[string]float64{}
	if v.N+v.Failures > 0 {
		m["success"] = 100 * float64(v.N) / float64(v.N+v.Failures)
	}
	if v.DurationN > 0 {
		m["duration"] = v.Duration
	}
	if v.SpeedN > 0 {
		m["speed"] = v.Speed
	}
	if v.N > 0 && v.First > 0 {
		m["first"] = v.First
		m["tail"] = v.Tail
	}
	if v.Input > 0 {
		m["cache"] = 100 * float64(v.Read) / float64(v.Input)
	}
	v.addStability(m)
	return m
}
func Advance(p Plan, row Row, r Result) (interval, hits int) {
	if r.Excluded || r.Candy == "wrong" && p.Candy == "exclude" {
		return p.Recovery, 0
	}
	if !p.Adaptive || !r.Known || r.Error != "" || row.Provisional {
		return p.Min, 0
	}
	interval = min(p.Max, max(row.Interval, p.Min))
	if row.Evidence.Alert {
		return p.Min, 0
	}
	// With observations available, require corroboration before reducing probe frequency.
	if row.Evidence.AsOf > 0 {
		if row.Evidence.Recent < 5 || !row.RealKnown {
			return p.Min, 0
		}
		if row.Evidence.Recent >= 20 && row.RealScore >= p.High && r.Score >= p.High {
			return min(interval*p.Factor, p.Max), 0
		}
	}
	if r.Score >= p.High {
		hits = row.Hits + 1
		if hits >= p.Streak {
			return min(interval*p.Factor, p.Max), 0
		}
	} else if r.Score < p.High {
		return max(p.Min, interval/2), 0
	}
	return
}

var Zone = time.FixedZone("Asia/Shanghai", 8*3600)

func Day(ts int64) string { return time.Unix(ts, 0).In(Zone).Format(time.DateOnly) }
