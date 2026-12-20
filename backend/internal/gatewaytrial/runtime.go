package gatewaytrial

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// A restarted process or a missed lease never inherits live traffic. A new
// explicit Switch is required even after the probe succeeds again.
type Runtime struct {
	Cache         *redis.Client
	Restricted    bool
	Lookup        func(context.Context, http.Header) int64
	epoch         atomic.Value
	failures      atomic.Int64
	active, total atomic.Int64
	fault         chan string
}

func New(r *redis.Client, restricted bool, lookup func(context.Context, http.Header) int64) *Runtime {
	return &Runtime{Cache: r, Restricted: restricted, Lookup: lookup, fault: make(chan string, 1)}
}
func (g *Runtime) Trip(reason string) {
	g.epoch.Store("")
	select {
	case g.fault <- reason:
	default:
	}
}
func (g *Runtime) Observe(code int, upstream bool) {
	if upstream || code < 500 {
		g.failures.Store(0)
		return
	}
	if g.failures.Add(1) >= 5 {
		g.failures.Store(0)
		g.Trip("local_errors")
	}
}

// Do not remove the heartbeat of a replacement instance that has already started.
var withdraw = redis.NewScript(`if redis.call('GET',KEYS[1]) == ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`)

func (g *Runtime) Run(ctx context.Context, probe func(context.Context) error) {
	var published []byte
	defer func() {
		g.epoch.Store("")
		if len(published) == 0 {
			return
		}
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = withdraw.Run(stop, g.Cache, []string{heartbeatKey}, published).Err()
	}()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var h heartbeat
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case reason := <-g.fault:
			h = heartbeat{Reason: reason}
			slog.Error("gateway trial switched to builtin", "reason", reason)
		case <-ticker.C:
		}
		check, cancel := context.WithTimeout(ctx, time.Second)
		if probe(check) == nil {
			fresh := h.Epoch == "" || time.Since(last) >= heartbeatTTL
			if fresh {
				h.Epoch = uuid.NewString()
			}
			h.Restricted = g.Restricted
			h.Active = g.active.Load()
			h.Total = g.total.Load()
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
	if err != nil || h.Epoch != epoch || s.Epoch != epoch || !s.permits(g.Restricted) {
		return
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
		if !eligible(r.Method, r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		g.total.Add(1)
		g.active.Add(1)
		defer g.active.Add(-1)
		next.ServeHTTP(w, r)
	})
}
