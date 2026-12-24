package qualityd

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// Group monitors are independent of the scoring plans and their routing weights.
type MonitorPlan struct {
	Group                                                            int64
	Enabled                                                          bool
	Model, Protocol                                                  string
	Minutes                                                          int
	CacheMin, CacheStop                                              float64
	FirstMaxSeconds, FirstStopSeconds                                float64
	RestoreMinutes, RetestMinutes                                    int
	CacheLowRounds, CacheStopRounds, FirstLowRounds, FirstStopRounds int
}

// Older plans and saved monitor rows have no recovery intervals or consecutive-round settings.
func (p *MonitorPlan) UnmarshalJSON(data []byte) error {
	type plan MonitorPlan
	v := plan{RestoreMinutes: 30, RetestMinutes: 5, CacheLowRounds: 3, CacheStopRounds: 3, FirstLowRounds: 3, FirstStopRounds: 3}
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
		for _, minutes := range []int{p.Minutes, p.RestoreMinutes, p.RetestMinutes} {
			if minutes < 1 || minutes > 10080 {
				return errors.New("监测、恢复和复检间隔须为 1～10080 分钟")
			}
		}
		if min(p.CacheLowRounds, p.CacheStopRounds, p.FirstLowRounds, p.FirstStopRounds) < 2 {
			return errors.New("连续异常次数至少为 2 次")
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

type MonitorMember struct {
	ID   int64
	Name string
	Note string
}

// Source and lease identifiers are only exchanged on the private API.
type MonitorTarget struct {
	Target
	Members         []MonitorMember
	Plan            MonitorPlan
	Upstream, Issue string
}
type MonitorBatch struct {
	Revision int64
	Targets  map[string]MonitorTarget
	Slots    int
}
type MonitorJob struct {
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
	MonitorTarget
	Last                                                         *Result
	Cache                                                        *MonitorCache
	Next, RestoreAt, ObserveSince                                int64
	CacheLowCount, CacheStopCount, FirstLowCount, FirstStopCount int
	Paused, Demoted, Running                                     bool
	Reason, Note                                                 string
}
type monitorState struct {
	Row   MonitorRow
	Lease string
	Until int64
}
type monitorStore map[string]*monitorState

type MonitorActions map[int64]map[int64]string

const (
	MonitorStop = "stop"
	MonitorLow  = "low"
)

type MonitorUpdate struct {
	Jobs    []MonitorJob
	Running []string
	Actions MonitorActions
}

func MonitorPassed(r Result) bool { return r.Candy == "pass" && r.Data["dubias"] == 100 }

func (m *MonitorRow) resetCounts() {
	m.CacheLowCount, m.CacheStopCount, m.FirstLowCount, m.FirstStopCount = 0, 0, 0, 0
}

func (m *MonitorRow) observe(now int64, note string) {
	m.resetCounts()
	m.Paused, m.Demoted = false, false
	m.RestoreAt, m.ObserveSince = 0, now
	m.Cache = nil
	m.Next = now + int64(m.Plan.Minutes)*60
	m.Note = note
}

func (m *MonitorRow) stop(now int64, reason string) {
	m.resetCounts()
	m.Paused, m.Demoted = true, false
	m.RestoreAt, m.ObserveSince = 0, 0
	m.Next = now + int64(m.Plan.RetestMinutes)*60
	m.Reason, m.Note = reason, ""
}

// The identity checks have passed. Recovery additionally requires a complete
// conversation and measured values for every enabled stop threshold.
func (p MonitorPlan) recoveryFailure(r Result) string {
	if r.Error != "" || len(r.Turns) != 2 || r.Data["success"] != 100 {
		return "两轮对话未完成"
	}
	if p.CacheStop > 0 {
		rate, ok := r.Data["cache"]
		if !ok {
			return "未测到续轮缓存率"
		}
		if rate < p.CacheStop {
			return fmt.Sprintf("续轮缓存率 %.2f%% 低于 %g%%", rate, p.CacheStop)
		}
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
		m.Next = now + int64(m.Plan.RetestMinutes)*60
	} else {
		m.Cache = v.Cache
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
		m.resetCounts()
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
	m.evaluateTraffic(now)
}

func (m *MonitorRow) evaluateTraffic(now int64) {
	p := m.Plan
	var c MonitorCache
	if m.Cache != nil {
		c = *m.Cache
	}
	// Count completed rounds only. Even a full window is just one reading.
	sustained := func(count *int, bad bool, rounds int) bool {
		if !bad {
			*count = 0
			return false
		}
		*count = min(*count+1, rounds)
		return *count == rounds
	}
	var stop, low []string
	cacheBad := func(limit float64) bool { return limit > 0 && c.Samples > 0 && c.Rate < limit && c.Peak < limit }
	slow := func(limit float64) bool {
		return limit > 0 && c.FirstMS > limit*1000 && (c.BestFirstMS == 0 || c.BestFirstMS > limit*1000)
	}
	cacheReason := func(limit float64, rounds int) string {
		return fmt.Sprintf("续轮缓存率 %.2f%% 低于 %g%%（连续 %d 次）", c.Rate, limit, rounds)
	}
	firstReason := func(limit float64, rounds int) string {
		return fmt.Sprintf("平均首字 %.3f 秒高于 %g 秒（连续 %d 次）", c.FirstMS/1000, limit, rounds)
	}
	if sustained(&m.CacheStopCount, cacheBad(p.CacheStop), p.CacheStopRounds) {
		stop = append(stop, cacheReason(p.CacheStop, p.CacheStopRounds))
	}
	if sustained(&m.FirstStopCount, slow(p.FirstStopSeconds), p.FirstStopRounds) {
		stop = append(stop, firstReason(p.FirstStopSeconds, p.FirstStopRounds))
	}
	if len(stop) > 0 {
		m.stop(now, strings.Join(stop, "，"))
		return
	}
	if sustained(&m.CacheLowCount, cacheBad(p.CacheMin), p.CacheLowRounds) {
		low = append(low, cacheReason(p.CacheMin, p.CacheLowRounds))
	}
	if sustained(&m.FirstLowCount, slow(p.FirstMaxSeconds), p.FirstLowRounds) {
		low = append(low, firstReason(p.FirstMaxSeconds, p.FirstLowRounds))
	}
	if len(low) > 0 {
		if !m.Demoted {
			m.RestoreAt = now + int64(p.RestoreMinutes)*60
		}
		m.Demoted = true
		m.ObserveSince = 0
		m.Reason, m.Note = strings.Join(low, "，"), ""
		return
	}
	cacheLimit := max(p.CacheMin, p.CacheStop)
	firstLimit := p.FirstMaxSeconds
	if firstLimit == 0 {
		firstLimit = p.FirstStopSeconds
	}
	switch {
	case m.CacheLowCount > 0 || m.FirstLowCount > 0 || m.CacheStopCount > 0 || m.FirstStopCount > 0:
		m.Note = "指标超出阈值，继续观察"
	case cacheLimit > 0 && c.Samples == 0, firstLimit > 0 && c.FirstMS <= 0:
		m.Note = "真实请求数据不足，维持当前调度状态"
	case c.Rate < cacheLimit, firstLimit > 0 && c.FirstMS > firstLimit*1000:
		m.Note = "期间有达标读数，继续观察"
	case m.Demoted:
		m.observe(now, "真实指标已达标，已恢复优先级，继续观察")
	default:
		m.ObserveSince = 0
		m.Reason, m.Note = "", "检测通过"
	}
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
			rows = append(rows, v.Row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Members[0].ID < rows[j].Members[0].ID })
	return rows, nil
}
func (states monitorStore) update() MonitorUpdate {
	u := MonitorUpdate{Actions: MonitorActions{}}
	for _, v := range states {
		if v.Lease != "" {
			u.Running = append(u.Running, v.Lease)
		}
		r := v.Row
		if !r.Paused && !r.Demoted {
			continue
		}
		action := MonitorLow
		if r.Paused {
			action = MonitorStop
		}
		if u.Actions[r.Group] == nil {
			u.Actions[r.Group] = map[int64]string{}
		}
		for _, a := range r.Members {
			u.Actions[r.Group][a.ID] = action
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
	if len(old) == 0 && len(b.Targets) == 0 {
		return old.update(), nil
	}
	states := monitorStore{}
	var due []string
	for source, t := range b.Targets {
		if len(t.Members) == 0 || t.Group != t.Plan.Group || !t.Plan.Enabled || !slices.Contains(s.cfg.Monitors, t.Plan) {
			continue
		}
		v := old[source]
		if v == nil {
			v = &monitorState{}
		}
		if (v.Row.Paused || v.Row.Demoted) && v.Row.Reason == "" {
			v.Row.Reason, v.Row.Note = v.Row.Note, ""
		}
		if v.Row.Plan != t.Plan || v.Row.Upstream != t.Upstream || v.Row.Protocol != t.Protocol || v.Row.Account != t.Account {
			// A new representative must not silently clear an existing quarantine.
			oldRow := v.Row
			v = &monitorState{Row: MonitorRow{Paused: oldRow.Paused, Demoted: oldRow.Demoted, Reason: oldRow.Reason, ObserveSince: oldRow.ObserveSince}}
			if oldRow.Paused {
				v.Row.Next = oldRow.Next + int64(t.Plan.RetestMinutes-oldRow.Plan.RetestMinutes)*60
			} else if oldRow.RestoreAt != 0 {
				v.Row.RestoreAt = oldRow.RestoreAt + int64(t.Plan.RestoreMinutes-oldRow.Plan.RestoreMinutes)*60
			}
		}
		v.Row.MonitorTarget = t
		if v.Until <= now || t.Issue != "" {
			v.Lease = ""
			v.Row.Running = false
		}
		if v.Row.Demoted && !v.Row.Paused {
			if v.Row.RestoreAt == 0 { // Existing demotions predate timed trials.
				v.Row.RestoreAt = now + int64(t.Plan.RestoreMinutes)*60
			}
			if v.Row.RestoreAt <= now && v.Lease == "" {
				v.Row.observe(now, "已恢复原优先级，等待新的真实请求")
			}
		}
		states[source] = v
		if t.Issue == "" && v.Lease == "" && v.Row.Next <= now {
			due = append(due, source)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		a, b := states[due[i]].Row, states[due[j]].Row
		if a.Paused != b.Paused {
			return a.Paused
		}
		if a.Next != b.Next {
			return a.Next < b.Next
		}
		return a.Account < b.Account
	})
	jobs := []MonitorJob{}
	for _, k := range due[:min(len(due), max(0, b.Slots))] {
		v := states[k]
		v.Lease = uuid.NewString()
		v.Until = now + 20*60
		v.Row.Running = true
		minutes := v.Row.Plan.Minutes
		jobs = append(jobs, MonitorJob{Source: k, ID: v.Lease, Recovery: v.Row.Paused, Minutes: minutes, ObserveSince: v.Row.ObserveSince})
	}
	if err := put(s.db, "monitor", "current", now, states); err != nil {
		return MonitorUpdate{}, err
	}
	u := states.update()
	u.Jobs = jobs
	return u, nil
}
func (s *Server) completeMonitor(result MonitorResult, now int64) (MonitorUpdate, error) {
	states, err := s.monitorStore()
	if err != nil {
		return MonitorUpdate{}, err
	}
	v := states[result.Source]
	if v == nil || v.Lease == "" || v.Lease != result.Result.ID || !slices.Contains(s.cfg.Monitors, v.Row.Plan) {
		return states.update(), nil
	}
	if result.Partial && result.Result.Candy != "wrong" {
		return states.update(), nil
	}
	if !result.Partial {
		v.Lease = ""
		v.Row.Running = false
	}
	v.Row.finish(result, now)
	if err = put(s.db, "monitor", "current", now, states); err != nil {
		return MonitorUpdate{}, err
	}
	return states.update(), nil
}
