package gatewaytrial

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// A restarted process or a missed lease never inherits live traffic. A new
// explicit Switch is required even after the probe succeeds again.
type Runtime struct {
	Cache      *redis.Client
	Restricted bool
	Lookup     func(context.Context, http.Header) int64
	epoch      atomic.Value
	mu         sync.Mutex
	failures   []Failure
	traffic    Traffic
	fault      chan rollback
}

func New(r *redis.Client, restricted bool, lookup func(context.Context, http.Header) int64) *Runtime {
	return &Runtime{Cache: r, Restricted: restricted, Lookup: lookup, fault: make(chan rollback, 1)}
}

func (g *Runtime) Trip(reason string, failures ...Failure) {
	epoch, _ := g.epoch.Swap("").(string)
	if epoch == "" {
		return
	}
	g.fault <- rollback{epoch: epoch, reason: reason, at: time.Now().UnixMilli(), failures: failures}
}

// A nil observation breaks the sequence, including upstream errors and balance rejections.
func (g *Runtime) Observe(failure *Failure) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if failure == nil {
		g.failures = nil
		return
	}
	g.failures = append(g.failures, *failure)
	if len(g.failures) == 5 {
		g.Trip("local_errors", g.failures...)
		g.failures = nil
	}
}

// Do not remove the heartbeat of a replacement instance that has already started.
var withdraw = redis.NewScript(`if redis.call('GET',KEYS[1]) == ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`)

func (g *Runtime) Run(ctx context.Context, probe func(context.Context) *Failure) {
	var published []byte
	var pending *rollback
	defer func() {
		g.epoch.Store("")
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		select {
		case b := <-g.fault:
			pending = &b
		default:
		}
		if pending != nil {
			_ = pending.save(stop, g.Cache)
		}
		if len(published) == 0 {
			return
		}
		_ = withdraw.Run(stop, g.Cache, []string{heartbeatKey}, published).Err()
	}()
	ticker := time.NewTimer(0)
	defer ticker.Stop()
	var h heartbeat
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-g.fault:
			pending = &b
			h = heartbeat{}
			slog.Error("gateway trial switched to builtin", "reason", b.reason)
		case <-ticker.C:
		}
		ticker.Reset(2 * time.Second)
		check, cancel := context.WithTimeout(ctx, time.Second)
		if pending != nil && pending.save(check, g.Cache) == nil {
			pending = nil
		}
		if pending != nil {
			cancel()
			continue
		}
		failure := probe(check)
		if failure == nil {
			fresh := h.Epoch == "" || time.Since(last) >= heartbeatTTL
			if fresh {
				h.Epoch = uuid.NewString()
			}
			h.Restricted = g.Restricted
			h.SupportsWave = true
			counts := g.traffic.Snapshot()
			h.Active, h.Total, h.LastMinute = counts.Active, counts.Total, &counts.LastMinute
			raw, _ := json.Marshal(h)
			if g.Cache.Set(check, heartbeatKey, raw, heartbeatTTL).Err() == nil {
				published = raw
				last = time.Now()
				if fresh {
					g.epoch.Store(h.Epoch)
				}
			}
		}
		cancel()
		if time.Since(last) >= heartbeatTTL {
			if failure != nil && ctx.Err() == nil {
				g.Trip("health_failed", *failure)
			}
			g.epoch.Store("")
			h.Epoch = ""
		}
	}
}

func eligible(method, path string) bool {
	switch method {
	case "GET":
		return path == "/v1/models" || path == "/backend-api/codex/models"
	case "POST":
		switch path {
		case "/v1/messages", "/v1/messages/count_tokens", "/v1/chat/completions", "/chat/completions", "/v1/responses", "/responses", "/backend-api/codex/responses", "/v1/embeddings", "/embeddings", "/messages/count_tokens":
			return true
		}
	}
	return false
}

// Decide is called only by an internal nginx subrequest without a body. A
// missing selection header means builtin, including lookup failures.
func (g *Runtime) Decide(w http.ResponseWriter, r *http.Request) {
	defer w.WriteHeader(http.StatusNoContent)
	if !eligible(r.Header.Get("X-Trial-Method"), r.Header.Get("X-Trial-Path")) {
		return
	}
	epoch, _ := g.epoch.Load().(string)
	if epoch == "" {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Millisecond)
	defer cancel()
	s, h, err := read(ctx, g.Cache)
	if err != nil || h.Epoch != epoch || h.Restricted != g.Restricted || !s.live(h) {
		return
	}
	if s.Mode == Wave {
		w := s.waveAt(time.Now().UnixMilli())
		s.Mode, s.Percent = Canary, w.Steps[w.Step-1]
		if s.Percent == 100 {
			s.Mode = Standalone
		}
	}
	if s.Mode != Standalone && !s.Select(g.Lookup(ctx, r.Header)) {
		return
	}
	w.Header().Set("X-Trial-Decision", "standalone")
}
func (g *Runtime) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_gateway_decide":
			g.Decide(w, r)
			return
		case "/health":
			next.ServeHTTP(w, r)
			return
		}
		if !g.traffic.Begin(r.Method, r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		defer g.traffic.Finish()
		next.ServeHTTP(w, r)
	})
}
