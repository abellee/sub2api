package qualityd

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// Group monitors are independent of the scoring plans and their routing weights.
type MonitorPlan struct {
	Group           int64
	Enabled         bool
	Model, Protocol string
	Minutes         int
	CacheMin        float64
}

func validateMonitors(plans []MonitorPlan) error {
	seen := map[int64]bool{}
	for _, p := range plans {
		if p.Group <= 0 || seen[p.Group] {
			return errors.New("请选择分组，每组只能配置一次监测")
		}
		seen[p.Group] = true
		if p.Minutes < 1 || p.Minutes > 10080 || p.CacheMin < 0 || p.CacheMin > 100 {
			return errors.New("监测间隔为 1～10080 分钟，缓存率为 0～100%")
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
	Source, ID string
	Recovery   bool
	Minutes    int
}
type MonitorCache struct {
	Samples, Minutes int
	Rate, Peak       float64
	FirstMS          float64
}
type MonitorResult struct {
	Source  string
	Result  Result
	Partial bool
	Cache   *MonitorCache
}
type MonitorRow struct {
	MonitorTarget
	Last                     *Result
	Cache                    *MonitorCache
	Next, LowSince           int64
	Paused, Demoted, Running bool
	Note                     string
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
func (m *MonitorRow) finish(v MonitorResult, now int64) {
	r := v.Result
	alreadyReported := m.Last != nil && m.Last.ID == r.ID && m.Paused
	previousNext := m.Next
	m.Last = &r
	minutes, threshold := m.Plan.Minutes, m.Plan.CacheMin
	interval := int64(minutes) * 60
	m.Next = now + interval
	fingerprint, known := r.Data["dubias"]
	switch {
	case r.Candy == "wrong" || known && fingerprint == 0:
		m.Paused = true
		m.Note = "指纹不匹配"
		if r.Candy == "wrong" {
			m.Note = "糖果题答错"
		}
	case !MonitorPassed(r):
		m.Note = "无法判定，保留当前调度状态"
	case m.Paused:
		m.Paused = false
		m.Note = "两项复测通过，已解除停调"
		m.Cache = v.Cache
		if v.Cache != nil && v.Cache.Samples > 0 && v.Cache.Rate >= threshold {
			m.Demoted = false
		}
		return
	default:
		m.Cache = v.Cache
		c := v.Cache
		switch {
		case c == nil || c.Samples == 0:
			m.LowSince = 0
			m.Note = "缺少缓存数据，保留当前优先级"
		case c.Rate >= threshold:
			m.LowSince = 0
			m.Demoted = false
			m.Note = "检测通过"
		case c.Peak >= threshold:
			m.LowSince = 0
			m.Note = "期间有达标读数，继续观察"
		default:
			if c.Minutes >= minutes {
				m.LowSince = now - interval
			}
			if m.LowSince == 0 {
				m.LowSince = now
			}
			if now-m.LowSince >= interval {
				m.Demoted = true
			}
			m.Note = "缓存率偏低，继续观察"
			if m.Demoted {
				m.Note = "缓存率持续偏低"
			}
		}
		return
	}
	m.LowSince = 0
	m.Cache = nil
	if alreadyReported {
		m.Next = previousNext
	} else if m.Paused {
		m.Next = now + 300
	} else {
		m.Next = now + min(interval, 300)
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
		if v.Row.Plan != t.Plan || v.Row.Upstream != t.Upstream || v.Row.Protocol != t.Protocol || v.Row.Account != t.Account {
			// A new representative must not silently clear an existing quarantine.
			v = &monitorState{Row: MonitorRow{Paused: v.Row.Paused, Demoted: v.Row.Demoted}}
		}
		v.Row.MonitorTarget = t
		if v.Until <= now || t.Issue != "" {
			v.Lease = ""
			v.Row.Running = false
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
		jobs = append(jobs, MonitorJob{Source: k, ID: v.Lease, Recovery: v.Row.Paused, Minutes: minutes})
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
