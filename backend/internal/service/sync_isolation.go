package service

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	DefaultCacheMissRecoveryRate           = 80.0
	DefaultCacheMissRecoveryRequests int64 = 3
)

// SyncIsolationWindow is persisted per user/source group, shared by all keys and servers.
type SyncIsolationWindow struct {
	CacheMissRecoveryCount int64                `json:"cache_miss_recovery_count,omitempty"`
	CacheMissCount         int64                `json:"cache_miss_count,omitempty"`
	CacheMissIsolated      bool                 `json:"cache_miss_isolated,omitempty"`
	Isolated               bool                 `json:"isolated"`
	Events                 []SyncIsolationEvent `json:"events"`
}

// Ordinary input alone determines entry. Recovery uses the share of all
// prompt tokens read from cache, including cache writes in the denominator.
type CacheMissUsage struct{ Input, Read, Creation int64 }

func (w *SyncIsolationWindow) ObserveCacheMiss(u CacheMissUsage, threshold, requests int64, recoveryRate float64, recoveryRequests int64) {
	if w.CacheMissIsolated {
		total := float64(u.Input) + float64(u.Read) + float64(u.Creation)
		if u.Read == 0 || 100*float64(u.Read)/total < recoveryRate {
			w.CacheMissRecoveryCount = 0
			return
		}
		w.CacheMissRecoveryCount++
		if w.CacheMissRecoveryCount >= recoveryRequests {
			w.CacheMissIsolated = false
			w.CacheMissRecoveryCount = 0
		}
		return
	}
	switch {
	case u.Read > 0 || u.Input < threshold:
		w.CacheMissCount = 0
	case w.CacheMissCount >= requests:
		w.CacheMissIsolated = true
		w.CacheMissCount = 0
	default:
		w.CacheMissCount++
	}
}

type SyncIsolationEvent struct {
	At     int64 `json:"at"`
	Stream bool  `json:"stream"`
}

func (w *SyncIsolationWindow) Observe(now time.Time, stream bool, enabled bool) bool {
	cutoff := now.Add(-time.Minute).UnixMilli()
	first := 0
	for first < len(w.Events) && w.Events[first].At <= cutoff {
		first++
	}
	w.Events = append(w.Events[first:], SyncIsolationEvent{At: now.UnixMilli(), Stream: stream})
	before := w.Isolated
	if !enabled {
		w.Isolated = false
	} else if !w.Isolated {
		if stream {
			w.Events = nil
		} else if len(w.Events) > 10 {
			w.Isolated = true
		}
	} else {
		streams := 0
		for _, event := range w.Events {
			if event.Stream {
				streams++
			}
		}
		if streams*10 > len(w.Events)*9 {
			w.Isolated = false
		}
	}
	if before != w.Isolated {
		w.Events = []SyncIsolationEvent{{At: now.UnixMilli(), Stream: stream}}
		if !w.Isolated && stream {
			w.Events = nil
		}
	}
	return before != w.Isolated
}

// PolicyGroupID keeps subscriptions, user pricing, RPM and matching rules shared
// across an automatic isolation move instead of granting a fresh allowance.
func (g *Group) PolicyGroupID() int64 {
	if g.SyncIsolationSourceGroupID > 0 {
		return g.SyncIsolationSourceGroupID
	}
	return g.ID
}

type SyncIsolationRepository interface {
	ObserveCacheMissIsolation(ctx context.Context, keyID, userID, groupID int64, tokens CacheMissUsage) (int64, bool, error)
	ObserveSyncIsolation(ctx context.Context, keyID, userID, groupID int64, stream bool, observedAt time.Time) (int64, bool, error)
}

const syncIsolationWorkerCount = 16

type syncIsolationObservation struct {
	usage                  bool
	tokens                 CacheMissUsage
	keyID, userID, groupID int64
	stream                 bool
	at                     time.Time
}

type syncIsolationWorkers struct {
	mu      sync.Mutex
	queues  [syncIsolationWorkerCount]syncIsolationQueue
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	stopped bool
}

type syncIsolationQueue struct {
	pending []syncIsolationObservation
	wake    chan struct{}
}

// QueueSyncIsolation never waits for database work and never retains a request,
// its body, credentials or cached auth objects. A user's keys share one FIFO.
func (s *APIKeyService) QueueSyncIsolation(key *APIKey, stream bool) {
	if s == nil || key == nil || key.Group == nil || (!key.Group.SyncIsolationEnabled && key.Group.SyncIsolationSourceGroupID == 0) {
		return
	}
	s.queueIsolation(key, syncIsolationObservation{stream: stream})
}

func tracksCacheMissIsolation(key *APIKey) bool {
	return key != nil && key.Group != nil && (key.Group.CacheMissIsolationEnabled || key.Group.SyncIsolationSourceGroupID != 0)
}

func observeCacheMissUsage(updater APIKeyQuotaUpdater, key *APIKey, usage *UsageLog, tokens UsageTokens) {
	svc, ok := updater.(*APIKeyService)
	if !ok || svc == nil || !tracksCacheMissIsolation(key) || usage.ImageCount > 0 || usage.VideoCount > 0 ||
		(usage.BillingMode != nil && *usage.BillingMode != string(BillingModeToken) && *usage.BillingMode != string(BillingModePerRequest)) ||
		tokens.InputTokens < 0 || tokens.CacheReadTokens < 0 || tokens.InputTokens+tokens.CacheReadTokens+tokens.CacheCreationTokens+usage.OutputTokens == 0 {
		return
	}
	svc.queueIsolation(key, syncIsolationObservation{usage: true, tokens: CacheMissUsage{Input: int64(tokens.InputTokens), Read: int64(tokens.CacheReadTokens), Creation: int64(tokens.CacheCreationTokens)}})
}

func (s *APIKeyService) queueIsolation(key *APIKey, event syncIsolationObservation) {
	repo, ok := s.groupRepo.(SyncIsolationRepository)
	if !ok {
		return
	}
	w := &s.syncIsolation
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	if w.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		w.cancel = cancel
		for i := range w.queues {
			w.queues[i].wake = make(chan struct{}, 1)
			w.wg.Add(1)
			go func(queue *syncIsolationQueue) {
				defer w.wg.Done()
				for {
					select {
					case <-ctx.Done():
						return
					case <-queue.wake:
						w.mu.Lock()
						batch := queue.pending
						queue.pending = nil
						w.mu.Unlock()
						for _, event := range batch {
							if ctx.Err() != nil {
								return
							}
							s.processSyncIsolation(ctx, repo, event)
						}
					}
				}
			}(&w.queues[i])
		}
	}
	event.keyID, event.userID, event.groupID, event.at = key.ID, key.UserID, key.Group.ID, time.Now()
	queue := &w.queues[uint64(key.UserID)%syncIsolationWorkerCount]
	// Only the stream rule has a one-minute window.
	first := 0
	for first < len(queue.pending) && !queue.pending[first].usage && event.at.Sub(queue.pending[first].at) >= time.Minute {
		first++
	}
	queue.pending = append(queue.pending[first:], event)
	select {
	case queue.wake <- struct{}{}:
	default:
	}
}

func (s *APIKeyService) processSyncIsolation(parent context.Context, repo SyncIsolationRepository, event syncIsolationObservation) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("sync isolation background panic", "user_id", event.userID, "group_id", event.groupID, "panic", recovered)
		}
	}()
	if !event.usage && time.Since(event.at) >= time.Minute {
		return
	}
	var groupID int64
	var changed bool
	var err error
	if event.usage {
		groupID, changed, err = repo.ObserveCacheMissIsolation(ctx, event.keyID, event.userID, event.groupID, event.tokens)
	} else {
		groupID, changed, err = repo.ObserveSyncIsolation(ctx, event.keyID, event.userID, event.groupID, event.stream, event.at)
	}
	if err != nil {
		if parent.Err() == nil {
			slog.Warn("sync isolation background update failed", "user_id", event.userID, "group_id", event.groupID, "error", err)
		}
		return
	}
	if changed || groupID != event.groupID {
		s.InvalidateAuthCacheByUserID(ctx, event.userID)
	}
}

func (s *APIKeyService) StopSyncIsolation() {
	if s == nil {
		return
	}
	w := &s.syncIsolation
	w.mu.Lock()
	w.stopped = true
	if w.cancel != nil {
		w.cancel()
	}
	for i := range w.queues {
		w.queues[i].pending = nil
	}
	w.mu.Unlock()
	w.wg.Wait()
}
