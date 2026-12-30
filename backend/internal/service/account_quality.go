package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/redis/go-redis/v9"
)

type qualityProtocolKey struct{}

func WithQualityProtocol(ctx context.Context, protocol string) context.Context {
	return context.WithValue(ctx, qualityProtocolKey{}, protocol)
}

type qualitySnapshot map[q.Point]q.Rank

func (g *OpenAIGatewayService) qualityRank(ctx context.Context, req OpenAIAccountScheduleRequest, id int64) (q.Rank, bool) {
	if g == nil || req.GroupID == nil || req.RequiredImageCapability != "" || req.RequireCompact || req.DisableStickyEscape {
		return q.Rank{}, false
	}
	scores := g.quality.Load()
	if scores == nil {
		return q.Rank{}, false
	}
	protocol, _ := ctx.Value(qualityProtocolKey{}).(string)
	rank, ok := (*scores)[q.Point{Group: *req.GroupID, Account: id, Model: req.RequestedModel, Protocol: protocol}]
	return rank, ok && rank.Until > time.Now().Unix()
}

func countQualityAttempts(attempts []AccountFailoverAttempt, status int, owner, phase, kind string, limited bool, get func(int64) *q.Live) {
	for i, a := range attempts {
		v := get(a.AccountID)
		if i > 0 {
			v.Retries++
		}
		final := i == len(attempts)-1
		if a.Result == "canceled" || final && status == 499 {
			v.Count("client")
			continue
		}
		if a.Result == "success" {
			continue
		}
		// A request may end in cancellation, platform error or a successful fallback after an independent provider failure.
		if !final {
			v.CountAttempt("provider", "upstream", "", a.StatusCode, false, false)
			continue
		}
		v.CountAttempt(owner, phase, kind, a.StatusCode, limited, false)
	}
}

type qualityScores = atomic.Pointer[qualitySnapshot]
type qualityWorker struct {
	ctx    context.Context
	cancel context.CancelFunc
}
type QualityBridge struct {
	watch      groupMonitoring
	monitor    *ChannelMonitorV2Service
	ctx        context.Context
	admissions chan struct{}
	checking   sync.Map                  // One in-flight admission per group and upstream credential.
	probes     map[q.Point]qualityWorker // owned by the bridge ticker
	url, token string
	db         *sql.DB
	repo       AccountRepository
	iq         *IQDetectService
	gateway    *OpenAIGatewayService
	cache      *redis.Client
	cancel     context.CancelFunc
	done       chan struct{}
	workers    chan struct{}
	wg         sync.WaitGroup
}

var qualityHTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func StartQualityBridge(db *sql.DB, repo AccountRepository, iq *IQDetectService, gateway *OpenAIGatewayService, cache *redis.Client, monitor *ChannelMonitorV2Service) *QualityBridge {
	ctx, cancel := context.WithCancel(context.Background())
	b := &QualityBridge{ctx: ctx, monitor: monitor, admissions: make(chan struct{}, 3), url: strings.TrimRight(os.Getenv("QUALITYD_URL"), "/"), token: os.Getenv("QUALITYD_TOKEN"), db: db, repo: repo, iq: iq, gateway: gateway, cache: cache, cancel: cancel, done: make(chan struct{}), workers: make(chan struct{}, 4)}
	if b.url == "" || len(b.token) < 32 {
		close(b.done)
		return b
	}
	go func() {
		defer close(b.done)
		if cache != nil && gateway != nil {
			b.watch.mu.Lock()
			if err := gateway.loadMonitorActions(ctx, cache); err != nil {
				slog.Warn("quality snapshot restore failed", "error", err)
			}
			if snapshot := gateway.monitors.Load(); snapshot != nil {
				b.watch.sources = snapshot.sources
			}
			b.watch.mu.Unlock()
		}
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			if err := b.tick(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("quality snapshot unavailable", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return b
}
func (b *QualityBridge) Stop() { b.cancel(); <-b.done; b.wg.Wait() }
func (b *QualityBridge) Do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	if b.url == "" || len(b.token) < 32 {
		return nil, errors.New("qualityd not enabled")
	}
	req, e := http.NewRequestWithContext(ctx, method, b.url+path, body)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := qualityHTTP.Do(req)
	if b.gateway != nil && method == http.MethodPut && err == nil && res.StatusCode == http.StatusOK &&
		(req.URL.Path == q.Prefix+"monitor" || req.URL.Path == q.Prefix+"config") {
		// The edit has committed even if the browser has already disconnected.
		refresh, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if e := b.refreshMonitorState(refresh); e != nil {
			slog.Warn("quality monitor refresh after save failed, retrying on next sync", "error", e)
		}
	}
	return res, err
}
func (b *QualityBridge) call(ctx context.Context, path string, in, out any) error {
	var buf bytes.Buffer
	m := "GET"
	if in != nil {
		m = "POST"
		if e := json.NewEncoder(&buf).Encode(in); e != nil {
			return e
		}
	}
	res, e := b.Do(ctx, m, "/internal/"+path, &buf)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var detail struct{ Message string }
		if json.NewDecoder(res.Body).Decode(&detail) == nil && detail.Message != "" {
			return errors.New(detail.Message)
		}
		return errors.New("质量服务未接受请求")
	}
	var v struct{ Data json.RawMessage }
	if e = json.NewDecoder(res.Body).Decode(&v); e != nil {
		return e
	}
	if out != nil {
		return json.Unmarshal(v.Data, out)
	}
	return nil
}

// Read the published rules together. Missing keys are valid on a fresh installation
// or when only group monitoring is enabled. Never install a partially decoded update.
func (g *OpenAIGatewayService) loadMonitorActions(ctx context.Context, cache *redis.Client) error {
	var snapshot monitorSnapshot
	var groups map[int64]errorGroup
	var ranks []q.Rank
	keys := []string{monitorKey, monitorSourcesKey, monitorTrialsKey, monitorRatingsKey, policyKey, qualityCacheKey, monitorTemporaryKey, monitorOAuthFirstKey}
	values, err := cache.MGet(ctx, keys...).Result()
	if err != nil {
		return err
	}
	for i, dest := range []any{&snapshot.actions, &snapshot.sources, &snapshot.trials, &snapshot.ratings, &groups, &ranks, &snapshot.decisions, &snapshot.oauthFirst} {
		if raw, ok := values[i].(string); ok {
			if err := json.Unmarshal([]byte(raw), dest); err != nil {
				return fmt.Errorf("decode %s: %w", keys[i], err)
			}
		}
	}
	g.errorMonitor.Store(&errorMonitor{cache, groups})
	g.monitors.Store(snapshot.at(time.Now().Unix()))
	g.installQualityRanks(ranks)
	return nil
}

// FollowQualityRanks subscribes before the first read so the gateway can accept
// requests as soon as this returns, without running probes or scoring jobs.
func (g *OpenAIGatewayService) FollowQualityRanks(ctx context.Context, cache *redis.Client) (<-chan struct{}, error) {
	subscription := cache.Subscribe(ctx, monitorKey)
	if err := g.loadMonitorActions(ctx, cache); err != nil {
		_ = subscription.Close()
		return nil, fmt.Errorf("gateway quality snapshot: %w", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer subscription.Close()
		changes := subscription.Channel()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-changes:
				if !ok {
					changes = nil
				}
			case <-ticker.C:
			}
			if err := g.loadMonitorActions(ctx, cache); err != nil && ctx.Err() == nil {
				slog.Warn("gateway keeping previous quality snapshot", "error", err)
			}
		}
	}()
	return done, nil
}

func (g *OpenAIGatewayService) installQualityRanks(list []q.Rank) {
	ranks := qualitySnapshot{}
	for _, r := range list {
		ranks[r.Point] = r
	}
	g.quality.Store(&ranks)
}

const qualityCacheKey = "account-quality:v1:ranks"

func (b *QualityBridge) tick(ctx context.Context) error {
	var snapshot struct {
		q.Config
		Pending []q.PendingEnrollment
	}
	if e := b.call(ctx, "config", nil, &snapshot); e != nil {
		return e
	}
	for _, pending := range snapshot.Pending {
		// Only confirm an existing commit. Never repeat a probe or create call on recovery.
		if time.Since(time.Unix(pending.At, 0)) < time.Minute {
			continue
		}
		matches, err := b.repo.FindByExtraField(ctx, admissionField, pending.ID)
		if err != nil {
			continue
		}
		a := q.Enrollment{ID: pending.ID}
		if len(matches) == 1 {
			a.Account = matches[0].ID
		}
		if err = b.call(ctx, "join", a, nil); err != nil {
			return err
		}
	}
	c := snapshot.Config
	if err := b.syncGroupMonitors(ctx, c); err != nil && ctx.Err() == nil {
		slog.Warn("quality group monitoring unavailable", "error", err)
	}
	b.stopDisabled(c)
	observed := time.Now().Unix() / 30 * 30
	batch := q.Batch{Revision: c.Revision, Slots: cap(b.workers) - len(b.workers)}
	for point := range b.probes {
		batch.Running = append(batch.Running, point)
	}
	groups := map[int64][]Account{}
	accounts := map[q.Point]*Account{}
	capacities := map[int64]int{}
	batch.Collected = observed
	selectedByPlan := make(map[string][]int64)
	for _, p := range c.Plans {
		if !p.Enabled {
			continue
		}
		pool, ok := groups[p.Group]
		if !ok {
			var e error
			pool, e = b.repo.ListSchedulableByGroupID(ctx, p.Group)
			if e != nil {
				return e
			}
			groups[p.Group] = pool
		}
		var selected []int64
		for i := range pool {
			a := &pool[i]
			if (len(p.Accounts) > 0 && !slices.Contains(p.Accounts, a.ID)) || !a.IsSchedulable() || !a.IsOpenAICompatible() || !a.IsModelSupported(p.Model) {
				continue
			}
			point := q.Point{Group: p.Group, Account: a.ID, Model: p.Model, Protocol: p.Protocol}
			if !p.PassiveOnly && (a.Type != AccountTypeAPIKey || a.GetOpenAIProtocolAPIKey() == "" || a.GetOpenAIBaseURL() == "" || a.ProxyID != nil) {
				batch.ObserveOnly = append(batch.ObserveOnly, point)
			} else if !p.PassiveOnly {
				accounts[point] = a
			}
			selected = append(selected, a.ID)
			if a.Concurrency > 0 {
				capacities[a.ID] = a.Concurrency
			}
			batch.Targets = append(batch.Targets, q.Target{Point: point, Name: a.Name})
		}
		selectedByPlan[p.Key()] = selected
	}
	b.stopMissing(accounts)
	for _, p := range c.Plans {
		if selected := selectedByPlan[p.Key()]; len(selected) > 0 {
			stats, e := b.observe(ctx, p, observed, selected)
			if e != nil {
				return e
			}
			for _, v := range stats {
				if v.Source == 0 {
					batch.Live = append(batch.Live, v)
				}
			}
		}
	}
	if len(capacities) > 0 && b.gateway.concurrencyService != nil {
		req := make([]AccountWithConcurrency, 0, len(capacities))
		for id, n := range capacities {
			req = append(req, AccountWithConcurrency{ID: id, MaxConcurrency: n})
		}
		if loads, err := b.gateway.concurrencyService.GetAccountsLoadBatch(ctx, req); err == nil {
			batch.Loads = make(map[int64]q.Load, len(loads))
			for id, l := range loads {
				if l != nil {
					batch.Loads[id] = q.Load{Current: l.CurrentConcurrency, Capacity: capacities[id], Waiting: l.WaitingCount}
				}
			}
		}
	}
	batch.Routing = b.routingWindows(ctx, c, observed)
	var update q.Update
	if e := b.call(ctx, "sync", batch, &update); e != nil {
		return e
	}
	b.gateway.installQualityRanks(update.Ranks)
	if b.cache != nil {
		raw, _ := json.Marshal(update.Ranks)
		_ = b.cache.Set(ctx, qualityCacheKey, raw, 3*time.Minute).Err()
	}
	for _, job := range update.Jobs {
		a := accounts[job.Point]
		if a == nil {
			continue
		}
		in := q.Input{Job: job, Key: a.GetOpenAIProtocolAPIKey(), URL: a.GetOpenAIBaseURL(), Upstream: a.GetMappedModel(job.Model)}
		jobCtx, cancel := context.WithCancel(ctx)
		b.probes[job.Point] = qualityWorker{jobCtx, cancel}
		b.workers <- struct{}{}
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer cancel()
			defer func() { <-b.workers }()
			if job.Plan.Candy != "off" {
				if d, e := b.iq.GetDetectionModels(jobCtx); e == nil && len(d.CandyPrompt) <= 32768 {
					in.Prompt = d.CandyPrompt
					in.Answer = d.CandyAnswer
				}
			}
			v := q.Probe(jobCtx, in)
			if e := b.call(ctx, "result", v, nil); e != nil {
				slog.Warn("quality result not stored", "account", job.Account, "error", e)
			}
		}()
	}
	return nil
}

func (b *QualityBridge) stopMissing(pool map[q.Point]*Account) {
	for point, worker := range b.probes {
		if pool[point] == nil {
			worker.cancel()
			delete(b.probes, point)
		}
	}
}

func (b *QualityBridge) stopDisabled(c q.Config) {
	if b.probes == nil {
		b.probes = make(map[q.Point]qualityWorker)
	}
	for point, w := range b.probes {
		p, ok := c.Find(point.Key())
		if w.ctx.Err() != nil || !ok || !p.Enabled || p.PassiveOnly || len(p.Accounts) > 0 && !slices.Contains(p.Accounts, point.Account) {
			w.cancel()
			delete(b.probes, point)
		}
	}
}
