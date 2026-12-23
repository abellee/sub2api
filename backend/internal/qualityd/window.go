package qualityd

import (
	"encoding/json"
	"fmt"
)

func pointItems[T any](db storage, kind string, p Point, from, to int64) ([]T, error) {
	prefix := p.IDKey() + "/"
	rows, err := db.Query("SELECT body FROM items WHERE kind=? AND k>=? AND k<? AND instr(substr(k,length(?)+1),'/')=0 AND at>=? AND at<? ORDER BY at", kind, prefix, prefix+"~", prefix, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var raw []byte
		var v T
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// The current window feeds the chart. Only a completed window changes normal routing.
func (s *Server) observeWindow(tx storage, r *Row, p Plan, traffic []Live, end, now int64) error {
	duration := int64(p.WindowMinutes) * 60
	stop := r.WindowStart + duration
	if end >= stop+duration { // After an outage, start fresh rather than reusing a stale rank.
		r.WindowStart, r.Reference = end, nil
		stop = end + duration
	}
	if end < r.WindowStart {
		return nil
	}
	cutoff := min(end, stop)
	var h history
	for _, v := range traffic {
		if v.Source == 0 && v.Bucket >= r.WindowStart {
			h.add(v, cutoff, p.WindowMinutes)
		}
	}
	h.exact.finish()
	r.Real = h.exact.Real
	r.Evidence = h.summarize(cutoff, p.WindowMinutes)
	r.ActiveSamples, r.ActiveMetrics = 0, nil
	if !p.PassiveOnly {
		samples, err := pointItems[map[string]float64](tx, "active", r.Point, r.WindowStart, min(stop, now+1))
		if err != nil {
			return err
		}
		r.ActiveSamples = len(samples)
		r.ActiveMetrics = activeMeans(samples)
	}
	refresh(r, p, s.cfg)
	at := cutoff
	if cutoff == stop {
		at-- // The closing observation belongs to the window just completed.
		grade := r.Grade
		if r.Provisional {
			grade.Known, grade.Score = false, 0
		}
		r.Reference = &grade
		if !p.PassiveOnly && p.Min > 0 {
			r.Interval, r.Hits = Advance(p, *r, Result{Grade: grade})
		} else {
			r.Interval = p.Min
		}
		// Only cap the routing reference, never the displayed score.
		if grade.Excluded || r.Evidence.Alert {
			grade.Score = min(50., grade.Score)
		}
		if r.Trial != nil && !p.PassiveOnly {
			r.Interval = 0
		}
		r.WindowStart = stop + int64(r.Interval)*60
		if !p.PassiveOnly {
			r.Next = max(r.Next, r.WindowStart)
		}
	}
	sample := Sample{Point: r.Point, At: at, Score: r.Score, Active: r.Active, Real: r.RealScore, Known: r.Known, ActiveKnown: r.ActiveKnown, RealKnown: r.RealKnown, Excluded: r.Excluded, ActiveSamples: r.ActiveSamples}
	return put(tx, "sample", fmt.Sprintf("%s/%d", r.IDKey(), at), at, sample)
}

func activeMeans(samples []map[string]float64) map[string]float64 {
	means := map[string]float64{}
	counts := map[string]int{}
	for _, sample := range samples {
		// Before duration was recorded, "cache" held history reuse instead.
		_, measured := sample["duration"]
		for metric, value := range sample {
			if metric == "fingerprint" {
				continue
			}
			if metric == "cache" && !measured {
				metric = "reuse"
			}
			means[metric] += value
			counts[metric]++
		}
	}
	for metric, n := range counts {
		means[metric] /= float64(n)
	}
	return means
}

type measurements struct {
	From, Until            int64
	Real                   Live
	Metrics, ActiveMetrics map[string]float64
	ActiveSamples          int
	Last                   *Result
}

// The chart and routing use scoring windows. Historical readings use complete
// traffic buckets and probe completion times, including the gaps between windows.
func (s *Server) measurements(p Point, until int64, minutes int) (measurements, error) {
	m := measurements{From: until - int64(minutes)*60, Until: until}
	traffic, err := pointItems[Live](s.db, "live", p, m.From, until)
	if err != nil {
		return m, err
	}
	var total Summary
	for _, v := range traffic {
		total.add(v)
	}
	total.finish()
	m.Real, m.Metrics = total.Real, total.Real.Data()
	rows, err := s.db.Query(`SELECT body FROM items WHERE kind='result' AND at>=? AND at<?
		AND json_extract(body,'$.Account')=? AND json_extract(body,'$.Group')=?
		AND json_extract(body,'$.Model')=? AND json_extract(body,'$.Protocol')=? ORDER BY at DESC`,
		m.From, until, p.Account, p.Group, p.Model, p.Protocol)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	var samples []map[string]float64
	for rows.Next() {
		var raw []byte
		var r Result
		if err := rows.Scan(&raw); err != nil {
			return m, err
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return m, err
		}
		if m.Last == nil {
			m.Last = &r
		}
		if len(r.Data) > 0 {
			samples = append(samples, r.Data)
		}
	}
	m.ActiveSamples, m.ActiveMetrics = len(samples), activeMeans(samples)
	return m, rows.Err()
}
