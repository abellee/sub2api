package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/lib/pq"
)

const monitorKey = "account-quality:v1:monitors"

type monitorActions = atomic.Pointer[q.MonitorActions]
type groupMonitoring struct {
	mu      sync.Mutex
	workers map[string]context.CancelFunc
}

// The gateway only needs the effective decision. Never overwrite an account's
// schedulable flag, cooldown, or an administrator's priority change.
func (g *OpenAIGatewayService) groupActions(group *int64) map[int64]string {
	if g != nil && group != nil {
		if actions := g.monitors.Load(); actions != nil {
			return (*actions)[*group]
		}
	}
	return nil
}

// AccountMonitorActions returns only restrictions for the account's current groups.
func (g *OpenAIGatewayService) AccountMonitorActions(accountID int64, groupIDs []int64) map[int64]string {
	actions := g.monitors.Load()
	if actions == nil {
		return nil
	}
	var result map[int64]string
	for _, groupID := range groupIDs {
		if action := (*actions)[groupID][accountID]; action != "" {
			if result == nil {
				result = make(map[int64]string)
			}
			result[groupID] = action
		}
	}
	return result
}

func monitorOrder[T any](actions map[int64]string, accounts []T, id func(T) int64) {
	if len(actions) == 0 {
		return
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		return actions[id(accounts[i])] != q.MonitorLow && actions[id(accounts[j])] == q.MonitorLow
	})
}
func (g *OpenAIGatewayService) monitorStopped(group *int64, id int64) bool {
	return g.groupActions(group)[id] == q.MonitorStop
}
func (g *OpenAIGatewayService) monitorLow(group *int64, id int64) bool {
	return g.groupActions(group)[id] == q.MonitorLow
}
func (g *OpenAIGatewayService) installMonitorActions(actions q.MonitorActions) {
	if len(actions) == 0 {
		g.monitors.Store(nil)
	} else {
		g.monitors.Store(&actions)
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

func monitorTargets(token string, plans []q.MonitorPlan, accounts []*Account) (map[string]q.MonitorTarget, map[string]*Account) {
	targets := map[string]q.MonitorTarget{}
	representatives := map[string]*Account{}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	for _, a := range accounts {
		for _, p := range plans {
			if !p.Enabled || !slices.Contains(a.GroupIDs, p.Group) {
				continue
			}
			base, key := a.GetOpenAIBaseURL(), a.GetOpenAIProtocolAPIKey()
			source := monitorSource(token, base, key)
			if source == "" {
				source = fmt.Sprintf("unsupported-%d", a.ID)
			}
			source = fmt.Sprintf("%d/%s", p.Group, source)
			t := targets[source]
			t.Group = p.Group
			t.Plan = p
			m := q.MonitorMember{ID: a.ID, Name: a.Name}
			switch {
			case !a.IsActive():
				m.Note = "账号未启用"
			case a.Type != AccountTypeAPIKey || !a.IsOpenAICompatible() || key == "":
				m.Note = "需要 OpenAI 兼容 API Key"
			case a.ProxyID != nil:
				m.Note = "代理账号无法直连检测"
			case q.CheckURL(base) != nil:
				m.Note = "需要直连 HTTPS 地址"
			case !a.IsModelSupported(p.Model):
				m.Note = "不支持所选模型"
			default:
				if representatives[source] == nil {
					representatives[source] = a
					t.Target = q.Target{Point: q.Point{Account: a.ID, Group: p.Group, Model: p.Model, Protocol: p.Protocol}, Name: a.Name}
					t.Upstream = a.GetMappedModel(p.Model)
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

func (b *QualityBridge) monitorPool(ctx context.Context, plans []q.MonitorPlan) (map[string]q.MonitorTarget, map[string]*Account, error) {
	var groups []int64
	for _, p := range plans {
		if p.Enabled {
			groups = append(groups, p.Group)
		}
	}
	if len(groups) == 0 {
		return nil, nil, nil
	}
	// Read membership independently of eligibility, so a stopped source still gets retested.
	rows, err := b.db.QueryContext(ctx, `SELECT ag.group_id, ag.account_id FROM account_groups ag JOIN groups g ON g.id=ag.group_id WHERE ag.group_id=ANY($1::bigint[]) AND g.deleted_at IS NULL AND g.status='active' AND g.platform='openai'`, pq.Array(groups))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ids []int64
	active := map[int64]bool{}
	for rows.Next() {
		var group, id int64
		if err = rows.Scan(&group, &id); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		active[group] = true
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	accounts, err := b.repo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	var enabled []q.MonitorPlan
	for _, p := range plans {
		if active[p.Group] {
			enabled = append(enabled, p)
		}
	}
	targets, reps := monitorTargets(b.token, enabled, accounts)
	return targets, reps, nil
}

// Aggregate by minute so a single good minute breaks a continuous low window.
// Real cache is compared on follow-ups, using the same session scope as qualityUsage.
const monitorUsage = `WITH traffic AS (
 SELECT created_at,first_token_ms, input_tokens+cache_read_tokens+cache_creation_tokens AS tokens,cache_read_tokens AS hit,
 nullif(session_id,'') IS NOT NULL AND lag(created_at) OVER (PARTITION BY account_id,api_key_id,group_id,model,inbound_endpoint,session_id ORDER BY created_at,id)>=created_at-interval '30 minutes' AS followup
 FROM usage_logs WHERE account_id=ANY($1::bigint[]) AND group_id=$2 AND created_at>=to_timestamp($3)-interval '30 minutes' AND created_at<to_timestamp($4)
 AND inbound_endpoint IN ('/v1/responses','/v1/chat/completions') AND output_tokens>0 AND coalesce(image_count,0)=0 AND coalesce(video_count,0)=0
), minutes AS (
 SELECT sum(tokens) total,sum(hit) cached,count(*) n FROM traffic WHERE followup AND created_at>=to_timestamp($3) AND tokens>0 AND hit BETWEEN 0 AND tokens GROUP BY date_trunc('minute',created_at)
), latency AS (
 SELECT sum(first_token_ms) total,count(*) n FROM traffic WHERE created_at>=to_timestamp($3) AND first_token_ms>0 GROUP BY date_trunc('minute',created_at)
) SELECT * FROM (
 SELECT coalesce(sum(n),0),count(*),coalesce(100.0*sum(cached)/sum(total),0),coalesce(max(100.0*cached/total),0) FROM minutes
) cache_stats CROSS JOIN (
 SELECT coalesce(sum(n),0),count(*),coalesce(sum(total)/sum(n),0),coalesce(min(total::numeric/n),0) FROM latency
) first_stats`

func (b *QualityBridge) monitorCache(ctx context.Context, t q.MonitorTarget, r q.Result, job q.MonitorJob) *q.MonitorCache {
	var ids []int64
	for _, a := range t.Members {
		ids = append(ids, a.ID)
	}
	var c q.MonitorCache
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	end := r.At / 60 * 60
	start := end - int64(job.Minutes)*60
	if job.ObserveSince > start {
		start = job.ObserveSince
	}
	if err := b.db.QueryRowContext(ctx, monitorUsage, pq.Array(ids), t.Group, start, end).Scan(
		&c.Samples, &c.Minutes, &c.Rate, &c.Peak, &c.FirstSamples, &c.FirstMinutes, &c.FirstMS, &c.BestFirstMS); err != nil {
		slog.Warn("quality monitor cache unavailable", "account", t.Account, "error", err)
		return nil
	}
	return &c
}

// Serialize result and sync responses so a late refresh cannot undo a new stop.
func (b *QualityBridge) exchangeMonitors(ctx context.Context, path string, payload any) (q.MonitorUpdate, error) {
	b.watch.mu.Lock()
	defer b.watch.mu.Unlock()
	var u q.MonitorUpdate
	if err := b.call(ctx, path, payload, &u); err != nil {
		return u, err
	}
	b.gateway.installMonitorActions(u.Actions)
	if b.cache != nil {
		raw, _ := json.Marshal(u.Actions)
		if err := b.cache.Set(ctx, monitorKey, raw, 0).Err(); err != nil {
			slog.Warn("quality actions sync failed", "error", err)
		} else if path == "monitor-result" {
			_ = b.cache.Publish(ctx, monitorKey, "refresh").Err()
		}
	}
	if path == "monitors" {
		for id, cancel := range b.watch.workers {
			if !slices.Contains(u.Running, id) {
				cancel()
			}
		}
	}
	return u, nil
}
func (b *QualityBridge) syncGroupMonitors(ctx context.Context, c q.Config) error {
	targets, reps, err := b.monitorPool(ctx, c.Monitors)
	if err != nil {
		return err
	}
	b.watch.mu.Lock()
	if b.watch.workers == nil {
		b.watch.workers = map[string]context.CancelFunc{}
	}
	slots := 4 - len(b.watch.workers)
	b.watch.mu.Unlock()
	update, err := b.exchangeMonitors(ctx, "monitors", q.MonitorBatch{Targets: targets, Slots: slots, Revision: c.Revision})
	if err != nil {
		return err
	}
	for _, job := range update.Jobs {
		t, a := targets[job.Source], reps[job.Source]
		if a == nil {
			continue
		}
		run, cancel := context.WithTimeout(ctx, 18*time.Minute)
		b.watch.mu.Lock()
		b.watch.workers[job.ID] = cancel
		b.watch.mu.Unlock()
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer cancel()
			defer func() { b.watch.mu.Lock(); delete(b.watch.workers, job.ID); b.watch.mu.Unlock() }()
			p := q.Plan{Group: t.Group, Model: t.Model, Protocol: t.Protocol, Tokens: 2048, Rounds: 1, Candy: "score", Dubias: true}
			in := q.Input{RetryDubias: t.Plan.RetryDubias, Job: q.Job{Target: t.Target, Plan: p, ID: job.ID}, Upstream: t.Upstream, URL: a.GetOpenAIBaseURL(), Key: a.GetOpenAIProtocolAPIKey()}
			if d, e := b.iq.GetDetectionModels(run); e == nil && len(d.CandyPrompt) <= 32768 {
				in.Prompt = d.CandyPrompt
				in.Answer = d.CandyAnswer
			}
			send := func(r q.Result, partial bool) {
				v := q.MonitorResult{Source: job.Source, Result: r, Partial: partial}
				if !partial && !job.Recovery && q.MonitorPassed(r) {
					v.Cache = b.monitorCache(run, t, r, job)
				}
				if _, e := b.exchangeMonitors(ctx, "monitor-result", v); e != nil && ctx.Err() == nil {
					slog.Warn("quality monitor result failed", "account", a.ID, "error", e)
				}
			}
			r := q.MonitorProbe(run, in, job.Recovery, func(r q.Result) { send(r, true) })
			send(r, false)
		}()
	}
	return nil
}
