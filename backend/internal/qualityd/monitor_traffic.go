package qualityd

import (
	"errors"
	"fmt"
)

type TimedCachePolicy struct {
	Minutes, MinSamples int
	Low, Stop           float64
}

func (p TimedCachePolicy) enabled() bool { return p.Low > 0 || p.Stop > 0 }

func (p TimedCachePolicy) validate() error {
	if p.Minutes < 1 || p.Minutes > 1440 || p.MinSamples < 1 || p.MinSamples > 1000000 {
		return errors.New("缓存时间窗须为 1～1440 分钟，最少续轮请求数须为 1～1000000")
	}
	if p.Low < 0 || p.Low > 100 || p.Stop < 0 || p.Stop > 100 || p.Low > 0 && p.Stop >= p.Low {
		return errors.New("时间窗缓存率须为 0～100%，停调阈值须低于降级阈值，0 表示关闭该项")
	}
	return nil
}

type TimedCacheReading struct {
	Since, Through int64
	Samples        int
	Rate           float64
	Demoted        bool
}

func (w TimedCacheReading) reason(minutes int, threshold float64) string {
	return fmt.Sprintf("近 %d 分钟续轮缓存率 %.2f%% 低于 %g%%（%d 次请求）", minutes, w.Rate, threshold, w.Samples)
}

// Traffic is read by the bridge. Only the owner of the monitor state advances
// the cursor, so retries and overlapping bridge instances cannot count twice.
type TrafficRequest struct {
	Source                     string
	From, Through, Since, Step int64
	WindowFrom, WindowThrough  int64
}
type TrafficReading struct {
	TrafficRequest
	Rounds []MonitorCache
	Window *MonitorCache
}
type TrafficBatch struct {
	Revision int64
	Readings []TrafficReading
}

func (m *MonitorRow) trafficRequest(source string, now int64) (TrafficRequest, bool) {
	p := m.Plan
	legacy := p.CacheMin > 0 || p.CacheStop > 0 || p.FirstMaxSeconds > 0 || p.FirstStopSeconds > 0
	if m.Paused || m.Issue != "" || !legacy && !p.TimedCache.enabled() {
		return TrafficRequest{}, false
	}
	step := int64(p.Minutes) * 60
	if m.TrafficThrough == 0 {
		// Continue from the last measured minute on upgrade. New plans start here.
		start := now
		if m.Last != nil && m.Last.At > 0 && m.Cache != nil {
			start = m.Last.At
		}
		m.TrafficThrough = max(start, m.ObserveSince) / 60 * 60
	}
	from := m.TrafficThrough
	// Bound each read. Longer outages are caught up over subsequent syncs.
	r := TrafficRequest{Source: source, From: from, Through: from, Since: m.ObserveSince, Step: step}
	if legacy {
		rounds := min(int64(monitorRounds), (now-from)/step, max(1, 86400/step))
		r.Through += rounds * step
	}
	// Use complete minutes, independently of the active probe and 20-round cadence.
	end := now / 60 * 60
	if p.TimedCache.enabled() && end > max(m.TimedCache.Through, m.TimedCache.Since) {
		r.WindowFrom = max(end-int64(p.TimedCache.Minutes)*60, m.TimedCache.Since, m.ObserveSince)
		r.WindowThrough = end
	}
	return r, r.Through > from || r.WindowThrough > 0
}

func (s *Server) recordTraffic(b TrafficBatch, now int64) (MonitorUpdate, error) {
	states, err := s.monitorStore()
	if err != nil {
		return MonitorUpdate{}, err
	}
	if b.Revision != s.cfg.Revision {
		return states.update(), nil
	}
	for _, reading := range b.Readings {
		v := states[reading.Source]
		if v == nil {
			continue
		}
		m := &v.Row
		if m.Paused || m.TrafficThrough != reading.From || m.ObserveSince != reading.Since || reading.Step != int64(m.Plan.Minutes)*60 || reading.Through > now || reading.Through != reading.From+int64(len(reading.Rounds))*reading.Step {
			continue
		}
		if reading.Window != nil {
			w := &m.TimedCache
			if !m.Plan.TimedCache.enabled() || reading.WindowThrough <= w.Through || reading.WindowThrough > now || reading.WindowFrom < w.Since {
				continue
			}
			w.Through, w.Samples, w.Rate = reading.WindowThrough, reading.Window.Samples, reading.Window.Rate
		}
		if len(reading.Rounds) == 0 && reading.Window != nil {
			m.evaluateTraffic(now, false)
		}
		for i := range reading.Rounds {
			m.Cache = &reading.Rounds[i]
			m.TrafficThrough += reading.Step
			m.evaluateTraffic(now, true)
			if m.Paused || m.Cache == nil {
				break // Stop or trial recovery starts a fresh window.
			}
		}
		if m.Paused {
			// A normal probe already in progress cannot release a traffic stop.
			v.Lease = ""
			m.Running = false
			states.protectLastSource(v)
		}
	}
	if err = put(s.db, "monitor", "current", now, states); err != nil {
		return MonitorUpdate{}, err
	}
	return states.update(), nil
}

// Keep the quarantine for full retests but suppress its routing action while
// this is the group's last schedulable source. Never change global flags.
func (states monitorStore) protectLastSource(changed *monitorState) {
	usable := map[int64]bool{}
	keep := map[int64]*monitorState{}
	for _, v := range states {
		r := &v.Row
		if !r.Available {
			continue
		}
		if !r.Paused {
			usable[r.Group] = true
			continue
		}
		prev := keep[r.Group]
		if prev == nil || r.Warning || (!prev.Row.Warning && (v == changed || prev != changed && r.Members[0].ID < prev.Row.Members[0].ID)) {
			keep[r.Group] = v
		}
	}
	for _, v := range states {
		g := v.Row.Group
		v.Row.Warning = !usable[g] && keep[g] == v
	}
}
