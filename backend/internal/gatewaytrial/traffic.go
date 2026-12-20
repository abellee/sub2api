package gatewaytrial

import (
	"sync"
	"time"
)

// Count actual arrivals locally. No per-request Redis writes or user identifiers.
type Traffic struct {
	mu            sync.Mutex
	active, total int64
	seconds       [60]struct{ at, count int64 }
}

type TrafficSnapshot struct {
	Active     int64 `json:"active"`
	Total      int64 `json:"total"`
	LastMinute int64 `json:"last_minute"`
}

func (t *Traffic) Begin(method, path string) bool {
	if !eligible(method, path) {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now().Unix()
	b := &t.seconds[now%60]
	if b.at != now {
		b.at, b.count = now, 0
	}
	b.count++
	t.active++
	t.total++
	return true
}

func (t *Traffic) Finish() {
	t.mu.Lock()
	t.active--
	t.mu.Unlock()
}

func (t *Traffic) Snapshot() TrafficSnapshot {
	return t.snapshotAt(time.Now().Unix())
}

func (t *Traffic) snapshotAt(now int64) TrafficSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := TrafficSnapshot{Active: t.active, Total: t.total}
	for _, b := range t.seconds {
		if b.at > now-60 && b.at <= now {
			s.LastMinute += b.count
		}
	}
	return s
}
