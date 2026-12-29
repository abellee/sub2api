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

type Lookup func(context.Context, http.Header) (int64, error)

type Runtime struct {
	Build      *Build
	Cache      *redis.Client
	Restricted bool
	Lookup     Lookup
	epoch      atomic.Value
	mu         sync.Mutex
	failures   []Failure
	traffic    Traffic
	fault      chan warning
}

func New(r *redis.Client, restricted bool, lookup Lookup) *Runtime {
	return &Runtime{Cache: r, Restricted: restricted, Lookup: lookup, fault: make(chan warning, 1)}
}

// Coalesce bursts without blocking a request or a billing worker.
func (g *Runtime) Trip(reason string, failures ...Failure) {
	epoch, _ := g.epoch.Load().(string)
	if epoch == "" {
		return
	}
	select {
	case g.fault <- warning{epoch: epoch, Alert: Alert{Warning: reason, WarnedAt: time.Now().UnixMilli()}, failures: failures}:
	default:
	}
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
	var pending *warning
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
	timer := time.NewTimer(0)
	defer timer.Stop()
	var last time.Time
	h := heartbeat{Build: g.Build, Restricted: g.Restricted, SupportsWave: true}
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-g.fault:
			pending = &b
			slog.Warn("gateway trial warning, routing unchanged", "reason", b.Warning)
		case <-timer.C:
			timer.Reset(2 * time.Second)
			check, cancel := context.WithTimeout(ctx, time.Second)
			failure := probe(check)
			if failure == nil {
				fresh := time.Since(last) >= heartbeatTTL
				if fresh {
					h.Epoch = uuid.NewString()
				}
				counts := g.traffic.Snapshot()
				h.Active, h.Total, h.LastMinute = counts.Active, counts.Total, &counts.LastMinute
				raw, _ := json.Marshal(h)
				// The last owner identifies health failures even after its heartbeat expires.
				_, err := g.Cache.TxPipelined(check, func(p redis.Pipeliner) error {
					if fresh {
						p.Set(check, ownerKey, h.Epoch, 0)
					}
					p.Set(check, heartbeatKey, raw, heartbeatTTL)
					return nil
				})
				if err == nil {
					published = raw
					last = time.Now()
					g.epoch.Store(h.Epoch)
				}
			} else if !last.IsZero() && time.Since(last) >= heartbeatTTL && ctx.Err() == nil {
				g.Trip("health_failed", *failure)
				last = time.Time{}
			}
			cancel()
		}
		if pending != nil {
			save, cancel := context.WithTimeout(ctx, time.Second)
			if pending.save(save, g.Cache) == nil {
				pending = nil
			}
			cancel()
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

// Decide runs before nginx submits the request body. An unavailable selector
// must fail the request, never silently change the selected gateway.
func Decide(w http.ResponseWriter, r *http.Request, cache *redis.Client, lookup Lookup) {
	target, err := destination(r, cache, lookup)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("X-Trial-Decision", target)
	w.WriteHeader(http.StatusNoContent)
}

func destination(r *http.Request, cache *redis.Client, lookup Lookup) (string, error) {
	if !eligible(r.Header.Get("X-Trial-Method"), r.Header.Get("X-Trial-Path")) {
		return Builtin, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Millisecond)
	defer cancel()
	s, h, err := read(ctx, cache)
	if err != nil {
		return "", err
	}
	if s.Mode == "" || s.Mode == Builtin {
		return Builtin, nil
	}
	if !s.valid() || s.Epoch == "" || (s.Mode == Wave && s.StartedAt <= 0) {
		return "", ErrPolicy
	}
	p := s.Policy
	if p.Mode == Wave {
		w := s.waveAt(time.Now().UnixMilli())
		p.Mode, p.Percent = Canary, w.Steps[w.Step-1]
		if p.Percent == 100 {
			p.Mode = Standalone
		}
	}
	if p.Mode != Standalone {
		id, err := lookup(ctx, r.Header)
		if err != nil {
			return "", err
		}
		if !p.Select(id) {
			return Builtin, nil
		}
	}
	if h.Epoch != "" && !s.permits(h) {
		return "", ErrNotReady
	}
	return Standalone, nil
}

func (g *Runtime) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_gateway_decide":
			Decide(w, r, g.Cache, g.Lookup)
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
