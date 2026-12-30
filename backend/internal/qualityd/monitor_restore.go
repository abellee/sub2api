package qualityd

import (
	"errors"
	"slices"
)

type MonitorRestore struct {
	Group, Account int64
	Minutes        int
	ErrorLimited   bool // Read by the bridge from the group's error monitor.
}

func (m *MonitorRow) hasTemporary(now int64) bool {
	for _, until := range m.TemporaryUntil {
		if until > now {
			return true
		}
	}
	return false
}

// Keep the decision and its deadline separate. A probe for a shared source
// still updates every member, including accounts with temporary access.
func (s *Server) restoreMonitor(in MonitorRestore, now int64) (MonitorUpdate, error) {
	if in.Minutes < 1 || in.Minutes > 10080 {
		return MonitorUpdate{}, errors.New("临时恢复时长须为 1～10080 分钟")
	}
	states, err := s.monitorStore()
	if err != nil {
		return MonitorUpdate{}, err
	}
	for _, v := range states {
		r := &v.Row
		if r.Group != in.Group || !slices.Contains(s.cfg.Monitors, r.Plan) ||
			!slices.ContainsFunc(r.Members, func(a MonitorMember) bool { return a.ID == in.Account }) {
			continue
		}
		if r.accountAction(in.Account) == "" && !(r.Plan.Errors.Enabled && in.ErrorLimited) {
			return MonitorUpdate{}, errors.New("该账号已无本组监测限制，请刷新查看")
		}
		if r.TemporaryUntil[in.Account] > now {
			return MonitorUpdate{}, errors.New("该账号已在临时恢复中")
		}
		if r.Paused && !r.hasTemporary(now) {
			r.TrafficThrough = now / 60 * 60
			r.TimedCache.Since = now
			r.Next = min(r.Next, now+int64(r.Plan.Minutes)*60)
		}
		if r.TemporaryUntil == nil {
			r.TemporaryUntil = make(map[int64]int64)
		}
		r.TemporaryUntil[in.Account] = now + int64(in.Minutes)*60
		if r.Paused {
			r.syncAccountFirst(now)
		}
		if err := put(s.db, "monitor", "current", now, states); err != nil {
			return MonitorUpdate{}, err
		}
		return s.monitorUpdate(states), nil
	}
	return MonitorUpdate{}, errors.New("账号不在当前监测组内，请刷新查看")
}
