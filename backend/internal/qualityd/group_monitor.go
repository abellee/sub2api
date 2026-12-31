package qualityd

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/scheduling"
	"github.com/google/uuid"
)

// Group monitors are independent of the scoring plans and their routing weights.
type MonitorPlan struct {
	Loss                                                                 LossPolicy
	Errors                                                               ErrorPolicy
	TimedCache                                                           TimedCachePolicy
	RetryDubias                                                          bool
	OAuthFirst                                                           bool
	Group                                                                int64
	Enabled                                                              bool
	Model, Protocol                                                      string
	Minutes                                                              int
	GroupCacheMin, GroupFirstMaxSeconds                                  float64
	CacheMin, CacheStop                                                  float64
	FirstMaxSeconds, FirstStopSeconds                                    float64
	RestoreMinutes, RetestMinutes                                        int
	CacheLowPercent, CacheStopPercent, FirstLowPercent, FirstStopPercent int
}

// Older plans and saved monitor rows have no recovery intervals or percentage settings.
func (p *MonitorPlan) UnmarshalJSON(data []byte) error {
	type plan MonitorPlan
	v := plan{Loss: LossPolicy{Minutes: 60, Interval: 5}, TimedCache: TimedCachePolicy{Minutes: 10, MinSamples: 20}, Errors: DefaultErrorPolicy(), RestoreMinutes: 30, RetestMinutes: 5, CacheLowPercent: 80, CacheStopPercent: 80, FirstLowPercent: 80, FirstStopPercent: 80}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*p = MonitorPlan(v)
	return nil
}

func validateMonitors(plans []MonitorPlan) error {
	seen := map[int64]bool{}
	for _, p := range plans {
		if p.Group <= 0 || seen[p.Group] {
			return errors.New("请选择分组，每组只能配置一次监测")
		}
		seen[p.Group] = true
		if p.Loss.Minutes < 1 || p.Loss.Minutes > 10080 || p.Loss.Interval < 0 || p.Loss.Interval > 10080 {
			return errors.New("倒挂统计窗口须为 1～10080 分钟，检测间隔须为 0～10080 分钟")
		}
		if err := p.TimedCache.validate(); err != nil {
			return err
		}
		if err := p.Errors.Validate(); err != nil {
			return err
		}
		for _, minutes := range []int{p.Minutes, p.RestoreMinutes, p.RetestMinutes} {
			if minutes < 1 || minutes > 10080 {
				return errors.New("监测、恢复和复检间隔须为 1～10080 分钟")
			}
		}
		for _, percent := range []int{p.CacheLowPercent, p.CacheStopPercent, p.FirstLowPercent, p.FirstStopPercent} {
			if percent < 1 || percent > 100 {
				return errors.New("异常占比须为 1～100%")
			}
		}
		if p.GroupCacheMin < 0 || p.GroupCacheMin > 100 || p.GroupFirstMaxSeconds < 0 {
			return errors.New("分组缓存率须为 0～100%，分组首字耗时不能为负")
		}
		if p.CacheMin < 0 || p.CacheMin > 100 || p.CacheStop < 0 || p.CacheStop > 100 || p.CacheMin > 0 && p.CacheStop >= p.CacheMin {
			return errors.New("缓存率须为 0～100%，停调阈值须低于降级阈值，0 表示关闭该项")
		}
		if p.FirstMaxSeconds < 0 || p.FirstStopSeconds < 0 || p.FirstStopSeconds > 0 && p.FirstStopSeconds <= p.FirstMaxSeconds {
			return errors.New("首字耗时不能为负，停调阈值须高于降级阈值，0 表示关闭该项")
		}
		if strings.TrimSpace(p.Model) == "" || strings.TrimSpace(p.Model) != p.Model || len(p.Model) > 160 || strings.ContainsAny(p.Model, "*\r\n") || (p.Protocol != "chat" && p.Protocol != "responses") {
			return errors.New("请指定监测模型和接口")
		}
	}
	return nil
}

type MonitorRating struct {
	SourceID          int64    `json:",omitempty"`
	Bias              *float64 `json:",omitempty"`
	Score             float64
	Outputs, Failures int
	Through           int64
}
type MonitorRatings map[int64]map[string]map[int64]MonitorRating

type MonitorMember struct {
	Ratings   map[string]MonitorRating `json:",omitempty"`
	Available bool
	ID        int64
	Name      string
	Note      string
}

// Source and lease identifiers are only exchanged on the private API.
type MonitorTarget struct {
	OAuth     bool       `json:",omitempty"`
	TrialPlan *TrialPlan `json:",omitempty"`
	History   CacheHistory
	Target
	Members         []MonitorMember
	Plan            MonitorPlan
	Upstream, Issue string
	Available       bool
}
type MonitorBatch struct {
	SameSource         bool
	CheckLosses        bool
	IndependentTraffic bool
	Revision           int64
	Targets            map[string]MonitorTarget
	Slots              int
}
type MonitorJob struct {
	DelaySeconds int
	Source, ID   string
	Recovery     bool
	Minutes      int
	ObserveSince int64
}
type MonitorCache struct {
	Samples, Minutes           int
	Rate, Peak                 float64
	FirstMS, BestFirstMS       float64
	FirstSamples, FirstMinutes int
}
type MonitorResult struct {
	Source  string
	Result  Result
	Partial bool
	Cache   *MonitorCache
}
type MonitorRow struct {
	GroupTraffic *GroupTraffic `json:",omitempty"`
	MonitorTarget
	TemporaryUntil                map[int64]int64 `json:",omitempty"`
	AccountFirst                  map[int64]*AccountFirst
	AccountThrough                int64
	VerifyFirst                   bool
	Last                          *Result
	Cache                         *MonitorCache
	Next, RestoreAt, ObserveSince int64
	CacheWindow, FirstWindow      MonitorWindow
	Paused, Demoted, Running      bool
	Reason, Note                  string
	Warning                       bool
	TrafficThrough                int64
	TimedCache                    TimedCacheReading
	Trial                         *CacheTrial
	RetryTrial                    bool
	CacheOnly                     bool `json:",omitempty"`
	TrialFocused                  bool
}
type monitorState struct {
	SharedSource string `json:",omitempty"`
	TrialFocus   int64
	SameSource   bool
	Row          MonitorRow
	Lease        string
	Until        int64
	Started      int64
}
type monitorStore map[string]*monitorState

type MonitorActions map[int64]map[int64]string

const (
	MonitorStop  = "stop"
	MonitorLow   = "low"
	MonitorTrial = "trial"
)

// One routing ticket per source, regardless of how many accounts share its key.
type TrialSource struct {
	Fast         bool `json:",omitempty"`
	Accounts     []int64
	Weight       float64
	ExtraPercent int `json:",omitempty"`
}
type TrialGroups map[int64][]TrialSource

type MonitorUpdate struct {
	OAuthFirst     map[int64]bool            `json:",omitempty"`
	CacheOnly      map[int64]map[int64]bool  `json:",omitempty"`
	TemporaryUntil map[int64]map[int64]int64 `json:",omitempty"`
	Candidates     []scheduling.Trial        `json:",omitempty"`
	Ratings        MonitorRatings
	Trials         TrialGroups
	Losses         []LossRequest
	Traffic        []TrafficRequest
	Jobs           []MonitorJob
	Running        []string
	Actions        MonitorActions
}

func MonitorPassed(r Result) bool { return r.Candy == "pass" && r.Data["dubias"] == 100 }

const monitorRounds = 20
const MonitorConcurrency = 4

// Each metric has its own last 20 valid readings. A missing reading does not
// advance the window or dilute a prior result.
type MonitorWindow struct {
	Values    []float64
	Low, Stop int
}

func (w *MonitorWindow) record(value, low, stop float64, below bool) {
	if len(w.Values) == monitorRounds {
		w.Values = w.Values[1:]
	}
	w.Values = append(w.Values, value)
	if len(w.Values) < monitorRounds {
		return
	}
	percent := func(limit float64) int {
		if limit == 0 {
			return 0
		}
		n := 0
		for _, v := range w.Values {
			if below && v < limit || !below && v > limit {
				n++
			}
		}
		return n * 100 / monitorRounds
	}
	w.Low, w.Stop = percent(low), percent(stop)
}

func (m *MonitorRow) observe(now int64, note string) {
	needsTrial := (m.Paused || m.RetryTrial) && m.Plan.HasCachePolicy() || m.VerifyFirst
	m.CacheWindow, m.FirstWindow = MonitorWindow{}, MonitorWindow{}
	m.Paused, m.Demoted = false, false
	m.RestoreAt, m.ObserveSince = 0, now
	m.Cache = nil
	m.TimedCache = TimedCacheReading{Since: now}
	if m.TrafficThrough != 0 {
		m.TrafficThrough = now / 60 * 60
	}
	m.Next = now + int64(m.Plan.Minutes)*60
	m.Note = note
	m.Trial = nil
	if needsTrial {
		m.Trial = &CacheTrial{Through: now}
		m.Note = "等待真实续轮请求验证缓存率"
		if m.VerifyFirst {
			m.Note = "等待真实请求验证首字耗时"
		}
	}
	m.RetryTrial = false
	if !needsTrial {
		m.CacheOnly = false
	}
}

func (m *MonitorRow) retestAt(now int64) int64 {
	minutes := m.Plan.RetestMinutes
	if m.hasTemporary(now) {
		minutes = min(minutes, m.Plan.Minutes)
	}
	return now + int64(minutes)*60
}

func (m *MonitorRow) stop(now int64, reason string) {
	m.Paused, m.Demoted = true, false
	m.AccountThrough = 0
	m.Trial, m.RetryTrial, m.CacheOnly = nil, false, false
	m.RestoreAt, m.ObserveSince = 0, 0
	m.Next = m.retestAt(now)
	m.Reason, m.Note = reason, ""
}

// Cache recovery is evaluated only on live follow-ups after the probe passes.
func (p MonitorPlan) recoveryFailure(r Result) string {
	if r.Error != "" || len(r.Turns) == 0 || r.Data["success"] != 100 {
		return "检测请求未成功"
	}
	if p.FirstStopSeconds > 0 {
		first := r.Data["first"] / 1000
		if first <= 0 {
			return "未测到首字耗时"
		}
		if first > p.FirstStopSeconds {
			return fmt.Sprintf("首字 %.3f 秒高于 %g 秒", first, p.FirstStopSeconds)
		}
	}
	return ""
}

func (m *MonitorRow) finish(v MonitorResult, now int64) {
	r := v.Result
	alreadyReported := m.Last != nil && m.Last.ID == r.ID && m.Paused
	m.Last = &r
	// The early candy result already started the retry timer.
	if alreadyReported && r.Candy == "wrong" {
		return
	}
	interval := int64(m.Plan.Minutes) * 60
	if m.Paused {
		m.Next = m.retestAt(now)
	} else {
		m.Next = now + interval
	}
	fingerprint, known := r.Data["dubias"]
	if r.Candy == "wrong" || known && fingerprint == 0 {
		reason := "指纹不匹配"
		if r.Candy == "wrong" {
			reason = "糖果题答错"
		}
		if m.Paused {
			m.Note = "复检未通过，" + reason
		} else {
			m.stop(now, reason)
		}
		return
	}
	if !MonitorPassed(r) {
		m.Note = "无法判定，保留当前调度状态"
		if !m.Paused {
			m.Next = now + min(interval, 300)
		}
		return
	}
	if m.Paused {
		if why := m.Plan.recoveryFailure(r); why != "" {
			m.Note = "复检未通过，" + why
			return
		}
		m.observe(now, "全套复检通过，已恢复调度，等待新的真实请求")
		return
	}
	// Older bridges sent a reading with each probe during rolling upgrades.
	if v.Cache != nil && m.TrafficThrough == 0 && m.Trial == nil {
		m.Cache = v.Cache
		m.evaluateTraffic(now, true)
	} else if m.Note == "无法判定，保留当前调度状态" {
		m.Note = ""
	}
}

func (m *MonitorRow) evaluateTraffic(now int64, round bool) {
	p := m.Plan
	var c MonitorCache
	if m.Cache != nil {
		c = *m.Cache
	}
	cacheEnabled := p.CacheMin > 0 || p.CacheStop > 0
	firstEnabled := p.FirstMaxSeconds > 0 || p.FirstStopSeconds > 0
	if round && cacheEnabled && c.Samples > 0 {
		m.CacheWindow.record(c.Rate, p.CacheMin, p.CacheStop, true)
	}
	if round && firstEnabled && c.FirstMS > 0 {
		m.FirstWindow.record(c.FirstMS/1000, p.FirstMaxSeconds, p.FirstStopSeconds, false)
	}
	// Live samples during a temporary restore cannot replace a full retest.
	if m.Paused {
		return
	}
	var stop, low []string
	w := &m.TimedCache
	ready := w.Through > 0 && w.Samples >= p.TimedCache.MinSamples
	// A single conversation can distort the raw rate. Never clear an existing
	// demotion on an undersized remainder. The 20-round checks stay independent.
	cacheImpact, firstImpact := m.cacheImpact(), m.firstImpact(0)
	lowWindow := ready && w.Rate < max(p.TimedCache.Low, p.TimedCache.Stop)
	if other := w.Other; other != nil {
		ready = other.Samples >= p.TimedCache.MinSamples
		lowWindow = ready && other.Rate < max(p.TimedCache.Low, p.TimedCache.Stop)
	}
	if cacheImpact != applyLimit {
		w.BelowStopSince = 0
	}
	if lowWindow && cacheImpact == applyLimit {
		if w.Rate < p.TimedCache.Stop {
			reason := w.reason(p.TimedCache.Minutes, p.TimedCache.Stop)
			if w.Concentrated {
				w.BelowStopSince = 0
				low = append(low, reason+"，单一会话占未命中输入过半，先降级观察")
			} else if w.BelowStopSince == 0 || w.Through-w.BelowStopSince < 60 {
				w.BelowStopSince = w.Through
				low = append(low, reason+"，先降级，下一分钟复核")
			} else {
				stop = append(stop, reason)
			}
		} else {
			low = append(low, w.reason(p.TimedCache.Minutes, p.TimedCache.Low))
		}
	}
	timeLow := len(low) > 0
	check := func(reasons *[]string, metric string, limit float64, unit string, actual, required int) {
		if limit > 0 && actual >= required {
			*reasons = append(*reasons, fmt.Sprintf("近 20 轮%s %g%s的占比 %d%%（阈值 %d%%）", metric, limit, unit, actual, required))
		}
	}
	if cacheImpact == applyLimit {
		check(&stop, "续轮缓存率低于", p.CacheStop, "%", m.CacheWindow.Stop, p.CacheStopPercent)
	}
	if firstImpact == applyLimit {
		check(&stop, "平均首字高于", p.FirstStopSeconds, " 秒", m.FirstWindow.Stop, p.FirstStopPercent)
	}
	hadStop := len(stop) > 0
	if hadStop && m.passiveOnly() {
		// No direct retest is possible. Keep a live recovery path.
		low = append(low, stop...)
		timeLow = false
		stop = nil
	}
	if len(stop) > 0 {
		m.stop(now, strings.Join(stop, "，"))
		return
	}
	if cacheImpact == applyLimit {
		check(&low, "续轮缓存率低于", p.CacheMin, "%", m.CacheWindow.Low, p.CacheLowPercent)
	}
	if firstImpact == applyLimit && p.FirstMaxSeconds > 0 && m.FirstWindow.Low >= p.FirstLowPercent {
		m.VerifyFirst = true
		check(&low, "平均首字高于", p.FirstMaxSeconds, " 秒", m.FirstWindow.Low, p.FirstLowPercent)
	}
	if len(low) > 0 {
		// A passing time window can only release a demotion caused by that window alone.
		w.Demoted = timeLow && len(low) == 1 && (!m.Demoted || w.Demoted)
		if !m.Demoted {
			m.CacheOnly = p.HasCachePolicy()
			m.RestoreAt = now + int64(p.RestoreMinutes)*60
		}
		if m.VerifyFirst || hadStop {
			m.CacheOnly = false
		}
		m.Demoted = true
		m.RetryTrial = p.HasCachePolicy() || m.VerifyFirst
		m.ObserveSince = 0
		m.Reason, m.Note = strings.Join(low, "，"), ""
		return
	}
	switch {
	case m.Demoted && (m.VerifyFirst && firstImpact == allowTraffic || !m.VerifyFirst && cacheImpact == allowTraffic):
		m.observe(now, "分组影响已减小，提前试运行")
	case m.Demoted && m.VerifyFirst:
		// A single better round must not release a first-token demotion.
		return
	case m.Demoted && cacheImpact == impactUnknown:
		return
	case m.Demoted && w.Demoted && ready:
		m.RetryTrial = false
		m.observe(now, "时间窗缓存率已达标，已恢复优先级，继续观察")
	case !round && (cacheEnabled || firstEnabled):
		return
	case !ready && (w.Demoted || !round):
		m.Note = "时间窗内有效续轮请求不足，继续观察"
	case cacheEnabled && c.Samples == 0, firstEnabled && c.FirstMS <= 0:
		m.Note = "缺少有效数据，保留已有记录"
	case cacheEnabled && len(m.CacheWindow.Values) < monitorRounds, firstEnabled && len(m.FirstWindow.Values) < monitorRounds:
		m.Note = "收集近 20 轮有效数据，继续观察"
	case m.Demoted:
		m.RetryTrial = false
		m.observe(now, "异常占比已回落，已恢复优先级，继续观察")
	default:
		m.ObserveSince = 0
		m.Reason, m.Note = "", "检测通过"
	}
}

// A stopped group owns no live rows or probe leases. Prune in the same
// transaction as the config change, including when the whole config is saved.
func (c Config) pruneMonitors(db storage, now int64) error {
	var states monitorStore
	if err := fetch(db, "monitor", "current", &states); err != nil {
		return err
	}
	changed := false
	for key, v := range states {
		i := slices.IndexFunc(c.Monitors, func(p MonitorPlan) bool { return p.Group == v.Row.Group && p.Enabled })
		if i < 0 {
			delete(states, key)
			changed = true
		} else if first := c.Monitors[i].OAuthFirst; v.Row.Plan.OAuthFirst != first {
			// Keep the running probe and its history valid across routing-only edits.
			v.Row.Plan.OAuthFirst = first
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return put(db, "monitor", "current", now, states)
}

func (c Config) monitorsGroup(group int64) bool {
	return slices.ContainsFunc(c.Monitors, func(p MonitorPlan) bool { return p.Group == group && p.Enabled })
}

// Refresh routing after an edit without scheduling probes or advancing traffic windows.
type MonitorSnapshot struct {
	MonitorUpdate
	ErrorGroups []int64
}

func (s *Server) monitorSnapshot() (MonitorSnapshot, error) {
	states, err := s.monitorStore()
	if err != nil {
		return MonitorSnapshot{}, err
	}
	snapshot := MonitorSnapshot{MonitorUpdate: s.monitorUpdate(states)}
	for _, p := range s.cfg.Monitors {
		if p.Enabled && p.Errors.Enabled {
			snapshot.ErrorGroups = append(snapshot.ErrorGroups, p.Group)
		}
	}
	return snapshot, nil
}

func (s *Server) monitorStore() (monitorStore, error) {
	states := monitorStore{}
	err := fetch(s.db, "monitor", "current", &states)
	return states, err
}
func (s *Server) monitorView() ([]MonitorRow, error) {
	states, err := s.monitorStore()
	if err != nil {
		return nil, err
	}
	rows := make([]MonitorRow, 0, len(states))
	for _, v := range states {
		if slices.Contains(s.cfg.Monitors, v.Row.Plan) {
			row := v.Row
			if row.Trial != nil {
				row.Trial.EarlySamples = row.earlySamples(time.Now().Unix())
				if row.Plan.GroupCacheMin > 0 {
					row.Trial.EarlySamples = min(fastTrialSamples, row.Plan.TimedCache.MinSamples)
				}
			}
			if row.Warning {
				row.Paused = false
			}
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Members[0].ID < rows[j].Members[0].ID })
	return rows, nil
}

// Routing preferences belong to the group even before the first account sync.
func (s *Server) monitorUpdate(states monitorStore) MonitorUpdate {
	u := states.update()
	u.OAuthFirst = make(map[int64]bool, len(s.cfg.Monitors))
	for _, p := range s.cfg.Monitors {
		if p.Enabled {
			u.OAuthFirst[p.Group] = p.OAuthFirst
		}
	}
	return u
}

func (states monitorStore) update() MonitorUpdate {
	u := MonitorUpdate{Ratings: MonitorRatings{}, Actions: MonitorActions{}, Trials: TrialGroups{}}
	usable := map[int64]bool{}
	fallback := map[int64]int64{}
	type memberKey struct{ group, account int64 }
	focusedIDs := map[memberKey]bool{}
	for _, v := range states {
		if v.Lease != "" && !slices.Contains(u.Running, v.Lease) {
			u.Running = append(u.Running, v.Lease)
		}
		r := v.Row
		// An empty group still owns its ratings while it gathers samples.
		if u.Ratings[r.Group] == nil {
			u.Ratings[r.Group] = map[string]map[int64]MonitorRating{}
		}
		if len(r.TemporaryUntil) > 0 {
			if u.TemporaryUntil == nil {
				u.TemporaryUntil = make(map[int64]map[int64]int64)
			}
			if u.TemporaryUntil[r.Group] == nil {
				u.TemporaryUntil[r.Group] = make(map[int64]int64)
			}
			maps.Copy(u.TemporaryUntil[r.Group], r.TemporaryUntil)
		}
		var trial TrialSource
		for _, a := range r.Members {
			for model, rating := range a.Ratings {
				if u.Ratings[r.Group][model] == nil {
					u.Ratings[r.Group][model] = map[int64]MonitorRating{}
				}
				u.Ratings[r.Group][model][a.ID] = rating
			}
			action := r.accountAction(a.ID)
			if a.Available {
				if action == MonitorTrial {
					trial.Accounts = append(trial.Accounts, a.ID)
					focusedIDs[memberKey{r.Group, a.ID}] = r.TrialFocused
					if r.Trial == nil && (fallback[r.Group] == 0 || a.ID < fallback[r.Group]) {
						fallback[r.Group] = a.ID
					}
				} else if action != MonitorStop {
					usable[r.Group] = true
				}
			}
			if action == "" {
				continue
			}
			if u.Actions[r.Group] == nil {
				u.Actions[r.Group] = map[int64]string{}
			}
			u.Actions[r.Group][a.ID] = action
			// Individual first-token restrictions still apply under a source trial.
			first := r.AccountFirst[a.ID]
			if r.CacheOnly && !r.VerifyFirst && !r.Paused && (first == nil || first.RestoreAt == 0 && first.TrialSince == 0) {
				if u.CacheOnly == nil {
					u.CacheOnly = make(map[int64]map[int64]bool)
				}
				if u.CacheOnly[r.Group] == nil {
					u.CacheOnly[r.Group] = make(map[int64]bool)
				}
				u.CacheOnly[r.Group][a.ID] = true
			}
		}
		if len(trial.Accounts) > 0 {
			u.Candidates = append(u.Candidates, v.trialEvidence(trial.Accounts))
			if r.Trial != nil {
				trial.ExtraPercent = r.Trial.ExtraPercent
			}
			trial.Fast = r.Plan.groupTrafficEnabled()
			trial.Weight = r.trialWeight()
			if r.TrialPlan != nil {
				trial.Weight = r.TrialPlan.Weight
			}
			u.Trials[r.Group] = append(u.Trials[r.Group], trial)
		}
	}
	// If all remaining accounts are in individual trials, keep one as a
	// fallback outside the sampled cohort as well.
	for group, id := range fallback {
		if !usable[group] {
			u.Actions[group][id] = MonitorLow
			for i, t := range u.Trials[group] {
				u.Trials[group][i].Accounts = slices.DeleteFunc(t.Accounts, func(a int64) bool { return a == id })
			}
			u.Trials[group] = slices.DeleteFunc(u.Trials[group], func(t TrialSource) bool { return len(t.Accounts) == 0 })
		}
	}
	for group, trials := range u.Trials {
		sort.Slice(trials, func(i, j int) bool { return trials[i].Accounts[0] < trials[j].Accounts[0] })
		if len(trials) > 2 {
			u.Trials[group] = slices.DeleteFunc(trials, func(t TrialSource) bool { return !focusedIDs[memberKey{group, t.Accounts[0]}] })
		}
	}
	return u
}
func (s *Server) syncMonitors(b MonitorBatch, now int64) (MonitorUpdate, error) {
	if b.Revision != s.cfg.Revision {
		return MonitorUpdate{}, errors.New("监测配置已更新")
	}
	old, err := s.monitorStore()
	if err != nil {
		return MonitorUpdate{}, err
	}
	if len(old) == 0 && len(b.Targets) == 0 && len(s.losses) == 0 {
		return s.monitorUpdate(old), nil
	}
	states := monitorStore{}
	var due []string
	var traffic []TrafficRequest
	active := make(map[string]bool)
	var lastStart int64
	for source, t := range b.Targets {
		if len(t.Members) == 0 || t.Group != t.Plan.Group || !t.Plan.Enabled || !slices.Contains(s.cfg.Monitors, t.Plan) {
			continue
		}
		v := old[source]
		if v == nil {
			v = &monitorState{SameSource: b.SameSource}
		}
		if (v.Row.Paused || v.Row.Demoted) && v.Row.Reason == "" {
			v.Row.Reason, v.Row.Note = v.Row.Note, ""
		}
		// Older rows persisted only the reason. Recognize the timed low line
		// specifically, never a stop, failed retest or first-token demotion.
		if v.Row.Trial != nil && !v.Row.CacheOnly && !v.Row.VerifyFirst && v.Row.Plan.TimedCache.Low > 0 &&
			strings.HasPrefix(v.Row.Reason, "近 ") && strings.HasSuffix(v.Row.Reason, "次请求）") && strings.Contains(v.Row.Reason, "分钟续轮缓存率") &&
			strings.Contains(v.Row.Reason, fmt.Sprintf("低于 %g%%（", v.Row.Plan.TimedCache.Low)) {
			v.Row.CacheOnly = true
		}
		// Changing the retry preference does not invalidate prior measurements.
		v.Row.Plan.RetryDubias = t.Plan.RetryDubias
		v.Row.Plan.Errors = t.Plan.Errors
		v.Row.Plan.GroupCacheMin = t.Plan.GroupCacheMin
		v.Row.Plan.GroupFirstMaxSeconds = t.Plan.GroupFirstMaxSeconds
		if !t.Plan.groupTrafficEnabled() || v.Row.Plan.TimedCache.Minutes != t.Plan.TimedCache.Minutes {
			v.Row.GroupTraffic = nil
		}
		v.Row.Plan.Loss = t.Plan.Loss
		// Editing the time window leaves the 20-round history and probe schedule intact.
		if v.Row.Plan.TimedCache != t.Plan.TimedCache {
			v.Row.Plan.TimedCache = t.Plan.TimedCache
			v.Row.TimedCache = TimedCacheReading{Since: v.Row.TimedCache.Since, Demoted: v.Row.TimedCache.Demoted && t.Plan.TimedCache.Low > 0}
		}
		// Enabling probes for an existing OAuth account keeps its live windows and trials.
		if t.OAuth && v.Row.Issue != "" && v.Row.Account == 0 && len(v.Row.Members) == 1 && v.Row.Members[0].ID == t.Account {
			v.Row.Target, v.Row.Upstream = t.Target, t.Upstream
			v.Row.Next = now
		}
		targetChanged := v.Row.Upstream != t.Upstream || v.Row.Protocol != t.Protocol || v.Row.Account != t.Account || v.Row.Model != t.Model
		if v.Row.Plan != t.Plan || targetChanged {
			// A new representative must not silently clear an existing quarantine.
			oldRow := v.Row
			v = &monitorState{SameSource: v.SameSource, Row: MonitorRow{Paused: oldRow.Paused, Warning: oldRow.Warning, Demoted: oldRow.Demoted, Reason: oldRow.Reason, ObserveSince: oldRow.ObserveSince, RetryTrial: oldRow.RetryTrial, CacheOnly: oldRow.CacheOnly}}
			v.Row.TimedCache.Since = oldRow.TimedCache.Since
			v.Row.TemporaryUntil = oldRow.TemporaryUntil
			v.Row.VerifyFirst = oldRow.VerifyFirst && t.Plan.FirstMaxSeconds > 0
			if oldRow.Plan.FirstMaxSeconds == t.Plan.FirstMaxSeconds && oldRow.Plan.FirstLowPercent == t.Plan.FirstLowPercent && oldRow.Model == t.Model {
				v.Row.AccountFirst, v.Row.AccountThrough = oldRow.AccountFirst, oldRow.AccountThrough
			}
			if oldRow.Trial != nil {
				// A different representative or model needs its own direct retest.
				if targetChanged {
					v.Row.stop(now, "检测目标已变更，等待重新复检")
					v.Row.Next = now
				} else {
					v.Row.Trial, v.Row.Last = oldRow.Trial, oldRow.Last
					v.Row.Next = oldRow.Next
				}
			} else if oldRow.Paused {
				v.Row.Next = oldRow.Next + int64(t.Plan.RetestMinutes-oldRow.Plan.RetestMinutes)*60
			} else if oldRow.RestoreAt != 0 {
				v.Row.RestoreAt = oldRow.RestoreAt + int64(t.Plan.RestoreMinutes-oldRow.Plan.RestoreMinutes)*60
			}
		}
		// The first upgraded bridge replays only the current trial. Old aggregate
		// windows cannot distinguish transferred conversations from valid turns.
		if b.SameSource && !v.SameSource {
			v.SameSource = true
			v.Row.CacheWindow = MonitorWindow{}
			v.Row.TimedCache = TimedCacheReading{Since: v.Row.TimedCache.Since, Demoted: v.Row.TimedCache.Demoted}
			if c := v.Row.Cache; c != nil {
				c.Samples, c.Minutes, c.Rate, c.Peak = 0, 0, 0, 0
			}
			if v.Row.Trial != nil {
				v.Row.Trial = &CacheTrial{Through: v.Row.ObserveSince}
			}
		}
		if t.History.Through == 0 && now-v.Row.History.Through < 3600 {
			t.History = v.Row.History
		}
		v.Row.MonitorTarget = t
		maps.DeleteFunc(v.Row.TemporaryUntil, func(id, until int64) bool {
			return until <= now || !slices.ContainsFunc(t.Members, func(a MonitorMember) bool { return a.ID == id })
		})
		// Rows written before first-token trials only retained the reason.
		if t.Plan.FirstMaxSeconds > 0 && (v.Row.Demoted || v.Row.Trial != nil) && strings.Contains(v.Row.Reason, "平均首字高于") {
			v.Row.VerifyFirst = true
		}
		if v.Row.Trial != nil && !v.Row.VerifyFirst && !t.Plan.HasCachePolicy() {
			v.Row.observe(now, "缓存阈值已关闭，已恢复调度")
		}
		if v.Until <= now || t.Issue != "" {
			v.Lease = ""
			v.Row.Running = false
		}
		if v.Row.Demoted && !v.Row.Paused {
			if v.Row.RestoreAt == 0 { // Existing demotions predate timed trials.
				v.Row.RestoreAt = now + int64(t.Plan.RestoreMinutes)*60
			}
			v.Row.RetryTrial = v.Row.Plan.HasCachePolicy() || v.Row.VerifyFirst
			if v.Row.RestoreAt <= now {
				v.Row.observe(now, "已恢复原优先级，等待新的真实请求")
			}
		}
		v.Row.syncAccountFirst(now)
		states[source] = v
		if v.Lease != "" {
			active[v.Lease] = true
		}
		lastStart = max(lastStart, v.Started)
		if b.IndependentTraffic {
			if request, ok := v.Row.trafficRequest(source, now); ok {
				traffic = append(traffic, request)
			}
		}
		if t.Issue == "" && (!t.OAuth || t.Available) && v.Lease == "" && v.Row.Next <= now {
			due = append(due, source)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		a, b := states[due[i]].Row, states[due[j]].Row
		if a.Paused != b.Paused {
			return a.Paused
		}
		// Among already-due retests give history a bounded head start. An older
		// pending retest still wins after at most one minute of waiting.
		if a.Paused {
			at, bt := a.Next-int64(15*(a.trialWeight()-1)), b.Next-int64(15*(b.trialWeight()-1))
			if at != bt {
				return at < bt
			}
		}
		if a.Next != b.Next {
			return a.Next < b.Next
		}
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		return a.Account < b.Account
	})
	jobs := []MonitorJob{}
	// Share only probes dispatched together. Each group still owns its live
	// traffic, thresholds, next check and ability to cancel its own result.
	type probeKey struct {
		account                   int64
		model, upstream, protocol string
		retry                     bool
	}
	shared := make(map[probeKey]string)
	slots := min(b.Slots, MonitorConcurrency-len(active))
	for _, k := range due {
		v := states[k]
		v.SharedSource = ""
		if r := v.Row; r.OAuth {
			key := probeKey{r.Account, r.Model, r.Upstream, r.Protocol, r.Plan.RetryDubias}
			if source, ok := shared[key]; ok {
				leader := states[source]
				v.SharedSource, v.Lease, v.Started, v.Until = source, leader.Lease, leader.Started, leader.Until
				v.Row.Running = true
				continue
			}
			if len(jobs) < slots {
				shared[key] = k
			}
		}
		if len(jobs) >= slots {
			continue
		}
		v.Lease = uuid.NewString()
		v.Started = max(now, lastStart+8)
		lastStart = v.Started
		v.Until = v.Started + 20*60
		v.Row.Running = true
		minutes := v.Row.Plan.Minutes
		jobs = append(jobs, MonitorJob{DelaySeconds: int(v.Started - now), Source: k, ID: v.Lease, Recovery: v.Row.Paused, Minutes: minutes, ObserveSince: v.Row.ObserveSince})
	}
	states.protectLastSource(nil)
	states.focusTrials(now)
	if err := put(s.db, "monitor", "current", now, states); err != nil {
		return MonitorUpdate{}, err
	}
	u := s.monitorUpdate(states)
	u.Jobs = jobs
	u.Traffic = traffic
	if b.CheckLosses {
		u.Losses = s.scheduleLosses(states, now)
	}
	return u, nil
}
func (s *Server) completeMonitor(result MonitorResult, now int64) (MonitorUpdate, error) {
	states, err := s.monitorStore()
	if err != nil {
		return MonitorUpdate{}, err
	}
	if result.Result.ID == "" || result.Partial && result.Result.Candy != "wrong" {
		return s.monitorUpdate(states), nil
	}
	var changed *monitorState
	for source, v := range states {
		if v.Lease != result.Result.ID || (source != result.Source && v.SharedSource != result.Source) || !slices.Contains(s.cfg.Monitors, v.Row.Plan) {
			continue
		}
		local := result
		local.Result.Target = v.Row.Target
		if !result.Partial {
			v.Lease, v.SharedSource = "", ""
			v.Row.Running = false
		}
		v.Row.finish(local, now)
		changed = v
	}
	if changed == nil {
		return s.monitorUpdate(states), nil
	}
	states.protectLastSource(changed)
	states.focusTrials(now)
	if err = put(s.db, "monitor", "current", now, states); err != nil {
		return MonitorUpdate{}, err
	}
	return s.monitorUpdate(states), nil
}

// Compare just the edited group so unrelated saves can proceed concurrently.
type MonitorEdit struct {
	Group        int64
	Before, Plan *MonitorPlan
}

func (s *Server) saveMonitor(edit MonitorEdit) (Config, error) {
	c := s.cfg
	i := slices.IndexFunc(c.Monitors, func(p MonitorPlan) bool { return p.Group == edit.Group })
	if (i < 0) != (edit.Before == nil) || i >= 0 && c.Monitors[i] != *edit.Before {
		return Config{}, errors.New("本组配置已更新，请重新载入本组后再保存")
	}
	c.Monitors = slices.Clone(c.Monitors)
	switch {
	case edit.Plan == nil && i >= 0:
		c.Monitors = slices.Delete(c.Monitors, i, i+1)
	case edit.Plan == nil || edit.Plan.Group != edit.Group:
		return Config{}, errors.New("请选择有效分组")
	case i < 0:
		c.Monitors = append(c.Monitors, *edit.Plan)
	default:
		c.Monitors[i] = *edit.Plan
	}
	if err := validateMonitors(c.Monitors); err != nil {
		return Config{}, err
	}
	c.Revision++
	tx, err := s.db.Begin()
	if err != nil {
		return Config{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.commitConfig(tx, c, time.Now().Unix()); err != nil {
		return Config{}, err
	}
	return s.cfg, nil
}
