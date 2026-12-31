package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/scheduling"
	"github.com/cespare/xxhash/v2"
	"github.com/lib/pq"
)

const monitorKey = "account-quality:v1:monitors"

const monitorSourcesKey = monitorKey + ":sources"
const monitorTrialsKey = monitorKey + ":trials"
const monitorRatingsKey = monitorKey + ":ratings"
const monitorTemporaryKey = monitorKey + ":temporary"
const monitorOAuthFirstKey = monitorKey + ":oauth-first"

type monitorActions = atomic.Pointer[monitorSnapshot]
type monitorSnapshot struct {
	oauthFirst map[int64]bool
	decisions  *monitorDecisions
	nextExpiry int64
	ratings    q.MonitorRatings
	trials     q.TrialGroups
	actions    q.MonitorActions
	sources    map[int64]int64
}
type groupMonitoring struct {
	candidates  atomic.Pointer[[]scheduling.Trial]
	preferences atomic.Pointer[monitorPreferences]
	scoring     atomic.Bool
	mu          sync.Mutex
	sources     map[int64]int64
	workers     map[string]context.CancelFunc
	reading     atomic.Bool
	refreshing  atomic.Bool
	history     atomic.Pointer[monitorHistory]
}

// The gateway only needs the effective decision. Never overwrite an account's
// schedulable flag, cooldown, or an administrator's priority change.
func (g *OpenAIGatewayService) groupActions(group *int64) map[int64]string {
	if g != nil && group != nil {
		if snapshot := g.currentMonitors(); snapshot != nil {
			return snapshot.actions[*group]
		}
	}
	return nil
}

// AccountMonitorActions returns only restrictions for the account's current groups.
func (g *OpenAIGatewayService) AccountMonitorActions(accountID int64, groupIDs []int64) map[int64]string {
	snapshot := g.currentMonitors()
	if snapshot == nil {
		return nil
	}
	var result map[int64]string
	for _, groupID := range groupIDs {
		if action := snapshot.actions[groupID][accountID]; action != "" {
			if result == nil {
				result = make(map[int64]string)
			}
			result[groupID] = action
		}
	}
	return result
}

// Group-aware trials use the full 15% cohort immediately. Other plans
// keep the shared 5% plus a possible boost for one cache recovery source.
func (r *errorRouting) applyCacheTrial(actions map[int64]string, sessionHash string, trials []q.TrialSource) {
	if len(actions) == 0 {
		return
	}
	hash := xxhash.Sum64String(sessionHash)
	for _, action := range actions {
		if action != q.MonitorTrial {
			continue
		}
		bucket := int(hash % 100)
		share := 5
		if len(trials) > 0 && trials[0].Fast {
			share = 15
		}
		if sessionHash != "" && bucket < share {
			r.preferCacheTrial = true
			// Use different bits from the cohort draw and stable source order on all gateways.
			total := 0.0
			for _, t := range trials {
				total += t.Weight
			}
			draw := (float64(hash/100) / (float64(^uint64(0)) / 100)) * total
			for _, t := range trials {
				draw -= t.Weight
				if draw < 0 {
					r.trialAccounts = t.Accounts
					break
				}
			}
			return
		}
		// Keep the immutable sampling decision separate from error cooldowns.
		r.limitedTrials = actions
		if sessionHash != "" && bucket < 15 {
			for _, t := range trials {
				if bucket < 5+t.ExtraPercent {
					r.preferCacheTrial = true
					r.trialAccounts = t.Accounts
					break
				}
			}
		}
		return
	}
}

// Only relax sampling after the entire normal selection (including demoted
// accounts and upstream rotation) is exhausted. The second pass keeps the
// same request exclusions, cooldowns and admission limits.
func selectWithTrialFallback[T any](ctx context.Context, choose func(context.Context) (T, error)) (T, error) {
	result, err := choose(ctx)
	if err == nil || ctx.Err() != nil {
		return result, err
	}
	r := routing(ctx)
	if r.limitedTrials == nil || !(errors.Is(err, ErrNoAvailableAccounts) || errors.Is(err, ErrNoAvailableCompactAccounts)) {
		return result, err
	}
	r.limitedTrials = nil
	return choose(context.WithValue(ctx, errorRoutingKey{}, r))
}

func monitorOrder[T any](actions map[int64]string, accounts []T, account func(T) *Account, r errorRouting) {
	if !r.oauthFirst && len(actions) == 0 && len(r.rank) == 0 {
		return
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		return r.accountTier(account(accounts[i]), actions) < r.accountTier(account(accounts[j]), actions)
	})
}
func (g *OpenAIGatewayService) monitorStopped(group *int64, id int64) bool {
	return g.groupActions(group)[id] == q.MonitorStop
}
func (g *OpenAIGatewayService) monitorLow(group *int64, id int64) bool {
	return g.groupActions(group)[id] == q.MonitorLow
}

// Isolation groups copy account bindings, so the same account ID is valid in both groups.
func monitorGroupSources(accounts []*Account) map[int64]int64 {
	sources := make(map[int64]int64)
	for _, a := range accounts {
		for _, group := range a.Groups {
			if group.SyncIsolationSourceGroupID > 0 {
				sources[group.ID] = group.SyncIsolationSourceGroupID
			}
		}
	}
	return sources
}

// Restrictions flow downwards. A stop takes precedence over a trial, then a demotion.
func (s *monitorSnapshot) inherit(child, source int64) {
	parent := s.actions[source]
	if len(parent) == 0 {
		return
	}
	local := s.actions[child]
	if len(local) == 0 {
		s.actions[child] = parent
		return
	}
	merged := maps.Clone(parent)
	for id, action := range local {
		if merged[id] != q.MonitorStop && (merged[id] != q.MonitorTrial || action == q.MonitorStop) {
			merged[id] = action
		}
	}
	s.actions[child] = merged
}

func newMonitorSnapshot(u q.MonitorUpdate, sources map[int64]int64) *monitorSnapshot {
	s := &monitorSnapshot{actions: maps.Clone(u.Actions), sources: sources, trials: u.Trials, ratings: u.Ratings, oauthFirst: u.OAuthFirst}
	if len(u.TemporaryUntil) > 0 || len(u.CacheOnly) > 0 {
		s.decisions = &monitorDecisions{Until: u.TemporaryUntil, Local: u.Actions, CacheOnly: u.CacheOnly}
	}
	for child, source := range sources {
		s.inherit(child, source)
	}
	return s
}

// A newly created isolation group can receive requests before the next pool refresh.
func (g *OpenAIGatewayService) monitorSourceGroup(ctx context.Context, group *int64) int64 {
	if g == nil || group == nil {
		return 0
	}
	for {
		s := g.currentMonitors()
		if s != nil && s.sources[*group] != 0 {
			return s.sources[*group]
		}
		current, _ := ctx.Value(ctxkey.Group).(*Group)
		if current == nil || current.ID != *group || current.SyncIsolationSourceGroupID == 0 {
			return 0
		}
		source := current.SyncIsolationSourceGroupID
		if s == nil || (len(s.actions[source]) == 0 && len(s.ratings[source]) == 0) {
			return source
		}
		next := *s
		next.actions = maps.Clone(s.actions)
		next.sources = map[int64]int64{*group: source}
		maps.Copy(next.sources, s.sources)
		next.inherit(*group, source)
		if g.monitors.CompareAndSwap(s, &next) {
			return source
		}
	}
}

// Lowercase only the host. A path or API key may be case-sensitive.
func monitorSource(token, base, key string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || key == "" || u.Host == "" {
		return ""
	}
	u.Host = strings.ToLower(u.Host)
	if u.Scheme == "https" {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	}
	base = strings.TrimSuffix(strings.TrimRight(u.String(), "/"), "/v1")
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte(base + "\x00" + key))
	return hex.EncodeToString(mac.Sum(nil))
}

func monitorTargets(gateway *OpenAIGatewayService, token string, plans []q.MonitorPlan, accounts []*Account) (map[string]q.MonitorTarget, map[string]*Account) {
	targets := map[string]q.MonitorTarget{}
	representatives := map[string]*Account{}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	for _, a := range accounts {
		// Group restrictions are separate from the administrator's global switch.
		if !a.Schedulable || !a.IsActive() {
			continue
		}
		base, key := a.GetOpenAIBaseURL(), a.GetOpenAIProtocolAPIKey()
		identity := monitorSource(token, base, key)
		if identity == "" {
			// Keep the existing per-account history across OAuth token rotations.
			identity = fmt.Sprintf("unsupported-%d", a.ID)
		}
		oauth := a.IsOpenAIOAuth()
		for _, p := range plans {
			if !p.Enabled || !slices.Contains(a.GroupIDs, p.Group) {
				continue
			}
			source := fmt.Sprintf("%d/%s", p.Group, identity)
			t := targets[source]
			t.Group = p.Group
			t.Plan = p
			supported := a.IsModelSupported(p.Model)
			available := a.IsSchedulable() && (a.Type != AccountTypeAPIKey || key != "") && a.IsOpenAICompatible() &&
				supported && a.GetModelRateLimitRemainingTime(p.Model) == 0 && !gateway.isOpenAIAccountModelRuntimeBlocked(a, p.Model)
			t.Available = t.Available || available
			m := q.MonitorMember{ID: a.ID, Name: a.Name, Available: available}
			switch {
			case oauth && !a.IsShadow() && !a.IsOpenAIAgentIdentity() && a.GetOpenAIAccessToken() == "" && a.GetOpenAIRefreshToken() == "":
				m.Note = "缺少 OAuth 授权，请重新授权"
			case oauth && a.ProxyID != nil && a.Proxy == nil:
				m.Note = "账号代理不可用"
			case !oauth && (a.Type != AccountTypeAPIKey || !a.IsOpenAICompatible() || key == ""):
				m.Note = "需要 OpenAI OAuth 或兼容 API Key"
			case !oauth && a.ProxyID != nil:
				m.Note = "代理账号无法直连检测"
			case !oauth && q.CheckURL(base) != nil:
				m.Note = "需要直连 HTTPS 地址"
			case !supported:
				m.Note = "不支持所选模型"
			default:
				if representatives[source] == nil {
					representatives[source] = a
					t.Target = q.Target{Point: q.Point{Account: a.ID, Group: p.Group, Model: p.Model, Protocol: p.Protocol}, Name: a.Name}
					t.Upstream = a.GetMappedModel(p.Model)
					if oauth {
						t.OAuth = true
						t.Protocol = "responses"
						t.Upstream = normalizeOpenAIModelForUpstream(a, t.Upstream)
					}
				}
			}
			t.Members = append(t.Members, m)
			if t.Account == 0 {
				t.Issue = m.Note
			} else {
				t.Issue = ""
			}
			targets[source] = t
		}
	}
	return targets, representatives
}

func (b *QualityBridge) monitorPool(ctx context.Context, plans []q.MonitorPlan) (map[string]q.MonitorTarget, map[string]*Account, map[int64]int64, error) {
	var groups []int64
	for _, p := range plans {
		if p.Enabled {
			groups = append(groups, p.Group)
		}
	}
	if len(groups) == 0 {
		return nil, nil, nil, nil
	}
	// Keep group-level stops eligible for retesting. monitorTargets excludes global disables.
	rows, err := b.db.QueryContext(ctx, `SELECT ag.group_id, ag.account_id FROM account_groups ag JOIN groups g ON g.id=ag.group_id WHERE ag.group_id=ANY($1::bigint[]) AND g.deleted_at IS NULL AND g.status='active' AND g.platform='openai'`, pq.Array(groups))
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	var ids []int64
	active := map[int64]bool{}
	for rows.Next() {
		var group, id int64
		if err = rows.Scan(&group, &id); err != nil {
			return nil, nil, nil, err
		}
		ids = append(ids, id)
		active[group] = true
	}
	if err = rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	accounts, err := b.repo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	var enabled []q.MonitorPlan
	for _, p := range plans {
		if active[p.Group] {
			enabled = append(enabled, p)
		}
	}
	targets, reps := monitorTargets(b.gateway, b.token, enabled, accounts)
	return targets, reps, monitorGroupSources(accounts), nil
}

// Serialize result and sync responses so a late refresh cannot undo a new stop.
func (b *QualityBridge) exchangeMonitors(ctx context.Context, path string, payload any) (q.MonitorUpdate, error) {
	b.watch.mu.Lock()
	defer b.watch.mu.Unlock()
	var u q.MonitorUpdate
	if err := b.call(ctx, path, payload, &u); err != nil {
		return u, err
	}
	b.applyMonitorUpdate(ctx, u, path != "monitor-result")
	return u, nil
}

func (b *QualityBridge) refreshMonitorState(ctx context.Context) error {
	b.watch.mu.Lock()
	defer b.watch.mu.Unlock()
	var state q.MonitorSnapshot
	if err := b.call(ctx, "monitor-state", nil, &state); err != nil {
		return err
	}
	b.applyMonitorUpdate(ctx, state.MonitorUpdate, true)
	old := b.gateway.errorMonitor.Load()
	if old == nil {
		return nil
	}
	groups := maps.Clone(old.groups)
	maps.DeleteFunc(groups, func(group int64, _ errorGroup) bool {
		return !slices.Contains(state.ErrorGroups, group)
	})
	if len(groups) == len(old.groups) {
		return nil
	}
	return b.installErrorPolicies(ctx, groups)
}

// Caller holds watch.mu until the matching policies and workers are in place.
func (b *QualityBridge) applyMonitorUpdate(ctx context.Context, u q.MonitorUpdate, cancelMissing bool) {
	b.watch.candidates.Store(&u.Candidates)
	snapshot := newMonitorSnapshot(u, b.watch.sources)
	// Publish the full restrictions for older gateways. Each updated gateway
	// applies the separate deadlines locally, even if synchronization stops.
	b.gateway.monitors.Store(snapshot.at(time.Now().Unix()))
	if b.cache != nil {
		raw, _ := json.Marshal(snapshot.actions)
		sources, _ := json.Marshal(snapshot.sources)
		trials, _ := json.Marshal(snapshot.trials)
		ratings, _ := json.Marshal(snapshot.ratings)
		temporary, _ := json.Marshal(snapshot.decisions)
		oauthFirst, _ := json.Marshal(snapshot.oauthFirst)
		if err := b.cache.MSet(ctx, monitorKey, raw, monitorSourcesKey, sources, monitorTrialsKey, trials, monitorRatingsKey, ratings, monitorTemporaryKey, temporary, monitorOAuthFirstKey, oauthFirst).Err(); err != nil {
			slog.Warn("quality actions sync failed", "error", err)
		} else {
			_ = b.cache.Publish(ctx, monitorKey, "refresh").Err()
		}
	}
	if cancelMissing {
		for id, cancel := range b.watch.workers {
			if !slices.Contains(u.Running, id) {
				cancel()
			}
		}
	}
}
func (b *QualityBridge) syncGroupMonitors(ctx context.Context, c q.Config) error {
	targets, reps, sources, err := b.monitorPool(ctx, c.Monitors)
	if err != nil {
		return err
	}
	b.attachPreferences(ctx, targets)
	b.attachMonitorHistory(ctx, targets)
	b.watch.mu.Lock()
	defer b.watch.mu.Unlock()
	if b.watch.workers == nil {
		b.watch.workers = map[string]context.CancelFunc{}
	}
	slots := q.MonitorConcurrency - len(b.watch.workers)
	var update q.MonitorUpdate
	batch := q.MonitorBatch{CheckLosses: true, IndependentTraffic: true, SameSource: true, Targets: targets, Slots: slots, Revision: c.Revision}
	if err := b.call(ctx, "monitors", batch, &update); err != nil {
		return err
	}
	b.watch.sources = sources
	b.applyMonitorUpdate(ctx, update, true)
	if len(update.Losses) > 0 {
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			b.collectLosses(ctx, update.Losses)
		}()
	}
	if err := b.syncErrorPolicies(ctx, targets); err != nil {
		return err
	}
	for _, job := range update.Jobs {
		t, a := targets[job.Source], reps[job.Source]
		if a == nil {
			continue
		}
		run, cancel := context.WithTimeout(ctx, 18*time.Minute)
		b.watch.workers[job.ID] = cancel
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer cancel()
			defer func() { b.watch.mu.Lock(); delete(b.watch.workers, job.ID); b.watch.mu.Unlock() }()
			send := func(r q.Result, partial bool) {
				v := q.MonitorResult{Source: job.Source, Result: r, Partial: partial}
				if _, e := b.exchangeMonitors(ctx, "monitor-result", v); e != nil && ctx.Err() == nil {
					slog.Warn("quality monitor result failed", "account", a.ID, "error", e)
				}
			}
			if job.DelaySeconds > 0 {
				select {
				case <-run.Done():
					return
				case <-time.After(time.Duration(job.DelaySeconds) * time.Second):
				}
				// The operator may have switched the account off while this job was queued.
				current, err := b.repo.GetByID(run, a.ID)
				if err != nil || current == nil || !current.Schedulable || !current.IsActive() {
					send(monitorProbeUnavailable(t, job.ID, "账号不可用，本轮未检测"), false)
					return
				}
				if t.OAuth {
					if !current.IsOpenAIOAuth() || !current.IsSchedulable() || !current.IsModelSupported(t.Model) || normalizeOpenAIModelForUpstream(current, current.GetMappedModel(t.Model)) != t.Upstream {
						send(monitorProbeUnavailable(t, job.ID, "账号状态或模型已变更，本轮未检测"), false)
						return
					}
					a = current
				}
			}
			in, issue := b.monitorProbeInput(run, t, a, job.ID)
			if issue != "" {
				send(monitorProbeUnavailable(t, job.ID, issue), false)
				return
			}
			if d, e := b.iq.GetDetectionModels(run); e == nil && len(d.CandyPrompt) <= 32768 {
				in.Prompt = d.CandyPrompt
				in.Answer = d.CandyAnswer
			}
			r := q.MonitorProbe(run, in, func(r q.Result) { send(r, true) })
			send(r, false)
		}()
	}
	if len(update.Traffic) > 0 && b.watch.reading.CompareAndSwap(false, true) {
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer b.watch.reading.Store(false)
			b.collectTraffic(ctx, c.Revision, update.Traffic, targets)
		}()
	}
	return nil
}
