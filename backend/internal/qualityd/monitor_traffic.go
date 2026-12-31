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

type OtherSessions struct {
	Samples int
	Rate    float64
}

type TimedCacheReading struct {
	Other          *OtherSessions `json:",omitempty"`
	Since, Through int64
	Samples        int
	Rate           float64
	Demoted        bool
	Concentrated   bool
	BelowStopSince int64
}

func (w TimedCacheReading) reason(minutes int, threshold float64) string {
	return fmt.Sprintf("近 %d 分钟续轮缓存率 %.2f%% 低于 %g%%（%d 次请求）", minutes, w.Rate, threshold, w.Samples)
}

// Trial totals are incremental. Low-volume groups can collect samples across
// many windows without repeatedly scanning all usage since the retest.
type CacheTrial struct {
	ExtraPercent           int `json:",omitempty"`
	EarlySamples           int `json:",omitempty"`
	FirstSamples           int
	FirstMS                float64
	Switched, Unidentified int
	Through, Tokens, Hits  int64
	MissUpperBound         int64
	Samples                int
	Rate                   float64
	Unrestricted           bool
}

type CacheHistory struct {
	Through int64
	Samples int
	Rate    float64
}

func (p MonitorPlan) HasCachePolicy() bool { return p.cacheThreshold() > 0 }

// Keep a base share for every source. Discount small samples and cap the
// advantage at 5:1, independent of the number of accounts on each source.
func (m MonitorTarget) trialWeight() float64 {
	rate := m.History.Rate / 100
	confidence := min(1.0, float64(m.History.Samples)/float64(max(1, m.Plan.TimedCache.MinSamples)))
	return 1 + 4*confidence*rate*rate*rate*rate
}

func (p MonitorPlan) cacheThreshold() float64 {
	return max(p.CacheMin, p.CacheStop, p.TimedCache.Low, p.TimedCache.Stop)
}

// History can shorten a successful cache-only trial. Never fail a trial
// early, count historical hits as new, or relax a stop or latency check.
func (m *MonitorRow) strongHistory(now int64) bool {
	h := m.History
	return m.CacheOnly && !m.VerifyFirst && h.Through > 0 && now-h.Through < 3600 &&
		h.Samples >= max(100, m.Plan.TimedCache.MinSamples) && h.Rate >= max(95, m.Plan.cacheThreshold())
}

func (m *MonitorRow) earlySamples(now int64) int {
	n := m.Plan.TimedCache.MinSamples
	if n <= 10 || !m.strongHistory(now) {
		return 0
	}
	return max(10, (n+1)/2)
}

func (m *MonitorRow) recordTrial(r TrafficReading, now int64) {
	t := m.Trial
	if r.Window.Samples > 0 && r.WindowTokens == 0 {
		return // A bridge predating token totals cannot advance a trial.
	}
	t.Through = r.WindowThrough
	t.Samples += r.Window.Samples
	t.Switched += r.Switched
	t.Unidentified += r.Unidentified
	t.Tokens += r.WindowTokens
	t.Hits += r.WindowHits
	// The sum of per-minute maxima bounds any single session without storing identifiers.
	t.MissUpperBound += r.LargestMiss
	if t.Tokens > 0 {
		t.Rate = 100 * float64(t.Hits) / float64(t.Tokens)
	}
	if m.VerifyFirst && r.Window.FirstSamples > 0 {
		n := t.FirstSamples + r.Window.FirstSamples
		t.FirstMS = (t.FirstMS*float64(t.FirstSamples) + r.Window.FirstMS*float64(r.Window.FirstSamples)) / float64(n)
		t.FirstSamples = n
	}
	p := m.Plan
	target := p.TimedCache.MinSamples
	if p.GroupCacheMin == 0 && t.Rate >= max(95, p.cacheThreshold()) {
		if early := m.earlySamples(now); early > 0 {
			target = early
		}
	}
	if p.GroupCacheMin > 0 && t.Rate >= max(p.GroupCacheMin, p.cacheThreshold()) {
		target = min(target, fastTrialSamples)
	}
	cacheReady := p.HasCachePolicy() && t.Tokens > 0 && t.Samples >= target
	firstReady := m.VerifyFirst && (t.FirstSamples >= monitorRounds ||
		p.GroupFirstMaxSeconds > 0 && t.FirstSamples >= fastTrialSamples && t.FirstMS <= min(p.FirstMaxSeconds, p.GroupFirstMaxSeconds)*1000)
	cacheImpact, firstImpact := m.cacheImpact(), m.firstImpact(0)
	cacheFailed := cacheReady && t.Rate < p.cacheThreshold() && cacheImpact == applyLimit
	firstFailed := firstReady && t.FirstMS > p.FirstMaxSeconds*1000 && firstImpact == applyLimit
	result := fmt.Sprintf("试运行 %d 次真实续轮，缓存率 %.2f%%", t.Samples, t.Rate)
	if cacheFailed && t.Rate < max(m.Plan.CacheStop, m.Plan.TimedCache.Stop) && !m.passiveOnly() && t.MissUpperBound <= (t.Tokens-t.Hits)/2 {
		m.stop(now, result+"，低于停调阈值")
		return
	}
	if firstFailed {
		result = fmt.Sprintf("试运行 %d 次平均首字 %.2f 秒，高于 %g 秒", t.FirstSamples, t.FirstMS/1000, m.Plan.FirstMaxSeconds)
	} else if cacheFailed {
		result += "，低于降级阈值"
	} else {
		if p.HasCachePolicy() && (!cacheReady || t.Rate < p.cacheThreshold() && cacheImpact == impactUnknown) ||
			m.VerifyFirst && (!firstReady || t.FirstMS > p.FirstMaxSeconds*1000 && firstImpact == impactUnknown) {
			return
		}
		if m.VerifyFirst {
			if !m.Plan.HasCachePolicy() {
				result = "试运行"
			}
			result += fmt.Sprintf("，平均首字 %.2f 秒", t.FirstMS/1000)
		}
		m.VerifyFirst = false
		m.observe(now, result+"，已恢复正常调度")
		m.Reason = ""
		return
	}
	m.Trial = nil
	m.Demoted, m.RetryTrial = true, true
	m.RestoreAt = now + int64(m.Plan.RestoreMinutes)*60
	m.Reason, m.Note = result, ""
	m.ObserveSince = 0
	m.TrafficThrough = now / 60 * 60
}

// Traffic is read by the bridge. Only the owner of the monitor state advances
// the cursor, so retries and overlapping bridge instances cannot count twice.
type TrafficRequest struct {
	GroupFrom, GroupThrough     int64
	AccountFrom, AccountThrough int64
	TrialSince                  map[int64]int64
	Source                      string
	From, Through, Since, Step  int64
	WindowFrom, WindowThrough   int64
}
type TrafficReading struct {
	GroupTraffic *GroupTraffic `json:",omitempty"`
	AccountMS    map[int64][]int64
	TrafficRequest
	Rounds                     []MonitorCache
	Window                     *MonitorCache
	WindowTokens, WindowHits   int64
	LargestMiss, LargestTokens int64
	LargestSamples             int
	Switched, Unidentified     int
}
type TrafficBatch struct {
	SameSource bool
	Revision   int64
	Readings   []TrafficReading
}

// A source without a direct probe can recover only through live traffic.
// Never lift an existing quarantine when a previously usable probe disappears.
func (m *MonitorRow) passiveOnly() bool { return m.Issue != "" }

func (m *MonitorRow) trafficRequest(source string, now int64) (TrafficRequest, bool) {
	p := m.Plan
	legacy := p.CacheMin > 0 || p.CacheStop > 0 || p.FirstMaxSeconds > 0 || p.FirstStopSeconds > 0
	step := int64(p.Minutes) * 60
	end := now / 60 * 60
	r := TrafficRequest{Source: source, Step: step, Since: m.ObserveSince}
	if p.groupTrafficEnabled() && (m.GroupTraffic == nil || end > m.GroupTraffic.Through) {
		r.GroupFrom, r.GroupThrough = end-int64(p.TimedCache.Minutes)*60, end
	}
	if m.Paused && !m.hasTemporary(now) || !legacy && !p.TimedCache.enabled() {
		r.From, r.Through = m.TrafficThrough, m.TrafficThrough
		return r, r.GroupThrough > 0
	}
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
	r.From, r.Through = from, from
	m.requestAccountFirst(&r, now)
	if t := m.Trial; t != nil {
		r.WindowFrom = t.Through
		r.WindowThrough = min(now/60*60, (t.Through/60+1440)*60)
		if r.WindowThrough <= r.WindowFrom {
			r.WindowFrom, r.WindowThrough = 0, 0
			return r, r.GroupThrough > 0
		}
		return r, true
	}
	if legacy {
		rounds := min(int64(monitorRounds), (now-from)/step, max(1, 86400/step))
		r.Through += rounds * step
	}
	// Use complete minutes, independently of the active probe and 20-round cadence.
	if p.TimedCache.enabled() && end > max(m.TimedCache.Through, m.TimedCache.Since) {
		r.WindowFrom = max(end-int64(p.TimedCache.Minutes)*60, m.TimedCache.Since, m.ObserveSince)
		r.WindowThrough = end
	}
	return r, r.GroupThrough > 0 || r.Through > from || r.WindowThrough > 0 || r.AccountThrough > 0
}

func (m *MonitorRow) recordNormalTraffic(reading TrafficReading, now int64) {
	if reading.Window != nil {
		w := &m.TimedCache
		if !m.Plan.TimedCache.enabled() || reading.WindowThrough <= w.Through || reading.WindowFrom < w.Since {
			return
		}
		if reading.Window.Samples < m.Plan.TimedCache.MinSamples || reading.Window.Rate >= m.Plan.TimedCache.Stop || reading.WindowThrough-w.Through > 60 {
			w.BelowStopSince = 0
		}
		w.Concentrated = reading.LargestMiss > (reading.WindowTokens-reading.WindowHits)/2
		w.Through, w.Samples, w.Rate = reading.WindowThrough, reading.Window.Samples, reading.Window.Rate
		w.Other = nil
		policy := m.Plan.TimedCache
		// Older bridges report only the miss count. Keep the old decision in that case.
		if w.Concentrated && reading.LargestSamples > 0 && w.Samples >= policy.MinSamples && w.Rate < max(policy.Low, policy.Stop) {
			w.BelowStopSince = 0
			w.Other = &OtherSessions{Samples: w.Samples - reading.LargestSamples}
			if tokens := reading.WindowTokens - reading.LargestTokens; tokens > 0 {
				hits := reading.WindowHits - (reading.LargestTokens - reading.LargestMiss)
				w.Other.Rate = 100 * float64(hits) / float64(tokens)
			}
		}
	}
	if len(reading.Rounds) == 0 && (reading.Window != nil || reading.GroupTraffic != nil) {
		m.evaluateTraffic(now, false)
	}
	for i := range reading.Rounds {
		m.Cache = &reading.Rounds[i]
		m.TrafficThrough += reading.Step
		m.evaluateTraffic(now, true)
		if m.Paused && !m.hasTemporary(now) || m.Cache == nil {
			break // Stop or trial recovery starts a fresh window.
		}
	}
}

func (s *Server) recordTraffic(b TrafficBatch, now int64) (MonitorUpdate, error) {
	states, err := s.monitorStore()
	if err != nil {
		return MonitorUpdate{}, err
	}
	if b.Revision != s.cfg.Revision {
		return s.monitorUpdate(states), nil
	}
	var stopped *monitorState
	for _, reading := range b.Readings {
		v := states[reading.Source]
		if v == nil {
			continue
		}
		m := &v.Row
		if v.SameSource && !b.SameSource {
			continue
		}
		if reading.GroupThrough > 0 {
			if reading.GroupThrough > now || reading.GroupTraffic == nil || m.GroupTraffic != nil && reading.GroupThrough <= m.GroupTraffic.Through {
				continue
			}
			m.GroupTraffic = reading.GroupTraffic
		}
		paused := m.Paused
		if paused && !m.hasTemporary(now) || m.TrafficThrough != reading.From || m.ObserveSince != reading.Since || reading.Step != int64(m.Plan.Minutes)*60 || reading.Through > now || reading.Through != reading.From+int64(len(reading.Rounds))*reading.Step {
			continue
		}
		if reading.WindowThrough > now {
			continue
		}
		trial := m.Trial
		if trial != nil && (reading.Window == nil || reading.WindowFrom != trial.Through || reading.WindowThrough <= trial.Through) {
			continue
		}
		m.recordAccountFirst(reading, now)
		if trial != nil {
			m.recordTrial(reading, now)
		} else {
			m.recordNormalTraffic(reading, now)
		}
		if m.Paused && !paused {
			// A normal probe already in progress cannot release a traffic stop.
			v.Lease = ""
			m.Running = false
			stopped = v
		}
	}
	states.protectLastSource(stopped)
	states.focusTrials(now)
	if err = put(s.db, "monitor", "current", now, states); err != nil {
		return MonitorUpdate{}, err
	}
	return s.monitorUpdate(states), nil
}

// Keep the quarantine for full retests but suppress its routing action while
// this is the group's last schedulable source. Never change global flags.
func (states monitorStore) protectLastSource(changed *monitorState) {
	usable := map[int64]bool{}
	normal := map[int64]bool{}
	keep := map[int64]*monitorState{}
	trial := map[int64]*monitorState{}
	for _, v := range states {
		r := &v.Row
		if !r.Available {
			continue
		}
		if r.Trial != nil {
			if prev := trial[r.Group]; prev == nil || r.trialWeight() > prev.Row.trialWeight() || r.trialWeight() == prev.Row.trialWeight() && r.Members[0].ID < prev.Row.Members[0].ID {
				trial[r.Group] = v
			}
			continue
		}
		if !r.Paused {
			usable[r.Group] = true
			if !r.Demoted && len(r.AccountFirst) == 0 {
				normal[r.Group] = true
				continue
			}
			for _, a := range r.Members {
				if a.Available && r.accountAction(a.ID) == "" {
					normal[r.Group] = true
					break
				}
			}
			continue
		}
		prev := keep[r.Group]
		if prev == nil || r.Warning || (!prev.Row.Warning && (v == changed || prev != changed && r.Members[0].ID < prev.Row.Members[0].ID)) {
			keep[r.Group] = v
		}
	}
	for _, v := range states {
		g := v.Row.Group
		v.Row.Warning = !usable[g] && trial[g] == nil && keep[g] == v
		if t := v.Row.Trial; t != nil {
			t.Unrestricted = !normal[g] && trial[g] == v
		}
	}
}
