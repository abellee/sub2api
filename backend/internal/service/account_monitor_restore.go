package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
)

// Keep the original decisions before inheritance so restoring a parent
// never hides a child's own restriction, or vice versa.
type monitorDecisions struct {
	CacheOnly map[int64]map[int64]bool
	Until     map[int64]map[int64]int64
	Local     q.MonitorActions
}

func (s *monitorSnapshot) at(now int64) *monitorSnapshot {
	if s.decisions == nil || len(s.decisions.Until) == 0 {
		return s
	}
	next := *s
	next.actions = maps.Clone(s.decisions.Local)
	next.nextExpiry = 0
	for group, ids := range s.decisions.Until {
		local := maps.Clone(next.actions[group])
		for id, until := range ids {
			if until <= now {
				continue
			}
			delete(local, id)
			if next.nextExpiry == 0 || until < next.nextExpiry {
				next.nextExpiry = until
			}
		}
		if len(local) == 0 {
			delete(next.actions, group)
		} else {
			next.actions[group] = local
		}
	}
	for child, source := range next.sources {
		next.inherit(child, source)
	}
	if next.nextExpiry == 0 && len(s.decisions.CacheOnly) == 0 {
		next.decisions = nil
	}
	return &next
}

func (g *OpenAIGatewayService) currentMonitors() *monitorSnapshot {
	for {
		s := g.monitors.Load()
		if s == nil || s.nextExpiry == 0 || time.Now().Unix() < s.nextExpiry {
			return s
		}
		next := s.at(time.Now().Unix())
		if g.monitors.CompareAndSwap(s, next) {
			return next
		}
	}
}

func (s *monitorSnapshot) restored(group, id, now int64) bool {
	return s != nil && s.decisions != nil && s.decisions.Until[group][id] > now
}

func (b *QualityBridge) RestoreMonitor(ctx context.Context, group, id int64, minutes int) (int64, error) {
	in := q.MonitorRestore{Group: group, Account: id, Minutes: minutes}
	m, v := b.gateway.errorGroup(&group)
	if _, ok := v.Members[id]; ok {
		raw, err := m.call(ctx, group, id, "read", "", "", 0, "").Text()
		var stats struct{ Stage int }
		if err != nil || json.Unmarshal([]byte(raw), &stats) != nil {
			return 0, errors.New("无法读取账号报错状态")
		}
		in.ErrorLimited = stats.Stage != 0
	}
	u, err := b.exchangeMonitors(ctx, "monitor-restore", in)
	if err != nil {
		return 0, err
	}
	return u.TemporaryUntil[group][id], nil
}
