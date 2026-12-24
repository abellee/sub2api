package qualityd

// Traffic is read by the bridge. Only the owner of the monitor state advances
// the cursor, so retries and overlapping bridge instances cannot count twice.
type TrafficRequest struct {
	Source                     string
	From, Through, Since, Step int64
}
type TrafficReading struct {
	TrafficRequest
	Rounds []MonitorCache
}
type TrafficBatch struct {
	Revision int64
	Readings []TrafficReading
}

func (m *MonitorRow) trafficRequest(source string, now int64) (TrafficRequest, bool) {
	p := m.Plan
	if m.Paused || m.Issue != "" || (p.CacheMin == 0 && p.CacheStop == 0 && p.FirstMaxSeconds == 0 && p.FirstStopSeconds == 0) {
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
	rounds := min(int64(monitorRounds), (now-from)/step, max(1, 86400/step))
	return TrafficRequest{Source: source, From: from, Through: from + rounds*step, Since: m.ObserveSince, Step: step}, rounds > 0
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
		for i := range reading.Rounds {
			m.Cache = &reading.Rounds[i]
			m.TrafficThrough += reading.Step
			m.evaluateTraffic(now)
			if m.Paused {
				// A normal probe already in progress cannot release a traffic stop.
				v.Lease = ""
				m.Running = false
				states.protectLastSource(v)
				break
			}
			if m.Cache == nil {
				break
			} // Trial recovery starts a fresh window.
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
