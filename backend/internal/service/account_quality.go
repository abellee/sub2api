package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/redis/go-redis/v9"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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

// Merge without mutating retry state owned by the caller. This covers legacy and previous-response selection.
func (g *OpenAIGatewayService) qualityExclusions(ctx context.Context, group *int64, model string, excluded map[int64]struct{}) map[int64]struct{} {
	scores := g.quality.Load()
	if group == nil || scores == nil {
		return excluded
	}
	protocol, _ := ctx.Value(qualityProtocolKey{}).(string)
	if protocol == "" {
		return excluded
	}
	now := time.Now().Unix()
	copied := false
	for k, v := range *scores {
		if k.Group == *group && k.Model == model && k.Protocol == protocol && v.Excluded && v.Until > now {
			if !copied {
				excluded = cloneExcludedAccountIDs(excluded)
				if excluded == nil {
					excluded = map[int64]struct{}{}
				}
				copied = true
			}
			excluded[k.Account] = struct{}{}
		}
	}
	return excluded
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
			v.Count(q.Cause("provider", "upstream", "", a.StatusCode, false, false))
			continue
		}
		v.Count(q.Cause(owner, phase, kind, a.StatusCode, limited, false))
	}
}

type qualityScores = atomic.Pointer[qualitySnapshot]
type QualityBridge struct {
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
	last       int64
	revision   int64
}

var qualityHTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func StartQualityBridge(db *sql.DB, repo AccountRepository, iq *IQDetectService, gateway *OpenAIGatewayService, cache *redis.Client) *QualityBridge {
	ctx, cancel := context.WithCancel(context.Background())
	b := &QualityBridge{url: strings.TrimRight(os.Getenv("QUALITYD_URL"), "/"), token: os.Getenv("QUALITYD_TOKEN"), db: db, repo: repo, iq: iq, gateway: gateway, cache: cache, cancel: cancel, done: make(chan struct{}), workers: make(chan struct{}, 4)}
	if b.url == "" || len(b.token) < 32 {
		close(b.done)
		return b
	}
	go func() {
		defer close(b.done)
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
	return qualityHTTP.Do(req)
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
		return errors.New("qualityd request rejected")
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

const qualityCacheKey = "account-quality:v1:ranks"

func (b *QualityBridge) tick(ctx context.Context) error {
	var c q.Config
	if e := b.call(ctx, "config", nil, &c); e != nil {
		return e
	}
	window := time.Now().Unix() / 300 * 300
	batch := q.Batch{Revision: c.Revision, Slots: cap(b.workers) - len(b.workers)}
	groups := map[int64][]Account{}
	accounts := map[q.Point]*Account{}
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
		for i := range pool {
			a := &pool[i]
			if (len(p.Accounts) > 0 && !slices.Contains(p.Accounts, a.ID)) || !a.IsSchedulable() || a.Type != AccountTypeAPIKey || !a.IsOpenAICompatible() || !a.IsModelSupported(p.Model) || a.GetOpenAIProtocolAPIKey() == "" || a.GetOpenAIBaseURL() == "" || a.ProxyID != nil {
				continue
			}
			point := q.Point{Group: p.Group, Account: a.ID, Model: p.Model, Protocol: p.Protocol}
			accounts[point] = a
			batch.Targets = append(batch.Targets, q.Target{Point: point, Name: a.Name})
		}
		if b.last != window || b.revision != c.Revision {
			stats, e := b.observe(ctx, p, window)
			if e != nil {
				return e
			}
			batch.Live = append(batch.Live, stats...)
		}
	}
	var update q.Update
	if e := b.call(ctx, "sync", batch, &update); e != nil {
		return e
	}
	b.last = window
	b.revision = c.Revision
	ranks := qualitySnapshot{}
	for _, r := range update.Ranks {
		ranks[r.Point] = r
	}
	b.gateway.quality.Store(&ranks)
	if b.cache != nil && len(c.Plans) > 0 {
		raw, _ := json.Marshal(update.Ranks)
		_ = b.cache.Set(ctx, qualityCacheKey, raw, 3*time.Minute).Err()
	}
	for _, job := range update.Jobs {
		a := accounts[job.Point]
		if a == nil {
			continue
		}
		in := q.Input{Job: job, Key: a.GetOpenAIProtocolAPIKey(), URL: a.GetOpenAIBaseURL(), Upstream: a.GetMappedModel(job.Model)}
		b.workers <- struct{}{}
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer func() { <-b.workers }()
			if job.Plan.Candy != "off" {
				if d, e := b.iq.GetDetectionModels(ctx); e == nil && len(d.CandyPrompt) <= 32768 {
					in.Prompt = d.CandyPrompt
					in.Answer = d.CandyAnswer
				}
			}
			v := q.Probe(ctx, in)
			if e := b.call(ctx, "result", v, nil); e != nil {
				slog.Warn("quality result not stored", "account", job.Account, "error", e)
			}
		}()
	}
	return nil
}

// Allow late account-attempt events to settle before closing a five-minute bucket.
func (b *QualityBridge) observe(ctx context.Context, p q.Plan, end int64) ([]q.Live, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	end -= 300
	ep := "/v1/responses"
	if p.Protocol == "chat" {
		ep = "/v1/chat/completions"
	}
	stats := map[int64]*q.Live{}
	get := func(id int64) *q.Live {
		if stats[id] == nil {
			stats[id] = &q.Live{Point: q.Point{Group: p.Group, Model: p.Model, Protocol: p.Protocol, Account: id}, Bucket: end - 300}
		}
		return stats[id]
	}
	args := []any{p.Group, p.Model, ep, end}
	rows, e := b.db.QueryContext(ctx, `
SELECT coalesce(account_id,0),coalesce(error_owner,''),coalesce(error_phase,''),coalesce(error_type,''),
       coalesce(upstream_status_code,0),coalesce(is_business_limited,false),status_code,
       coalesce(jsonb_path_query_first(upstream_errors,'$[*].failover_result')->'attempts','[]'::jsonb)
FROM ops_error_logs WHERE group_id=$1 AND model=$2 AND inbound_endpoint=$3 AND stream
  AND created_at>=to_timestamp($4)-interval '5 minutes' AND created_at<to_timestamp($4)`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var owner, phase, kind string
		var code, status int
		var limited bool
		var attempts []AccountFailoverAttempt
		var raw []byte
		if e = rows.Scan(&id, &owner, &phase, &kind, &code, &limited, &status, &raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &attempts); e != nil {
			return nil, e
		}
		if len(attempts) == 0 {
			if id == 0 && owner == "provider" {
				owner = ""
			}
			get(id).Count(q.Cause(owner, phase, kind, code, limited, status == 499))
			continue
		}
		countQualityAttempts(attempts, status, owner, phase, kind, limited, get)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	// Never credit a canceled, failed, or superseded billable attempt as a success.
	good, e := b.db.QueryContext(ctx, `
WITH events AS (
 SELECT api_key_id, client_request_id, status_code, jsonb_path_query_first(upstream_errors,'$[*].failover_result') f
 FROM ops_error_logs WHERE group_id=$1 AND model=$2 AND inbound_endpoint=$3 AND stream
   AND created_at>=to_timestamp($4)-interval '60 minutes' AND created_at<to_timestamp($4)+interval '5 minutes'
), blocked AS (
 SELECT api_key_id, 'client:'||client_request_id rid, coalesce(a->>'account_id','') aid
 FROM events LEFT JOIN LATERAL jsonb_array_elements(NULLIF(f->'attempts','null'::jsonb)) a ON true
 WHERE a->>'result'<>'success' OR a IS NULL OR status_code=499
)
SELECT u.account_id,count(*),count(*) FILTER(WHERE first_token_ms>30000),
       sum(input_tokens+cache_read_tokens+cache_creation_tokens),sum(cache_read_tokens),
       percentile_disc(.5) WITHIN GROUP(ORDER BY first_token_ms),
       percentile_disc(.95) WITHIN GROUP(ORDER BY first_token_ms)
FROM usage_logs u WHERE group_id=$1 AND model=$2 AND inbound_endpoint=$3 AND stream
  AND created_at>=to_timestamp($4)-interval '5 minutes' AND created_at<to_timestamp($4)
  AND coalesce(image_count,0)=0 AND coalesce(video_count,0)=0 AND output_tokens>0 AND first_token_ms>0
  AND NOT EXISTS (SELECT 1 FROM blocked WHERE blocked.api_key_id=u.api_key_id
    AND (u.request_id=rid OR u.request_id=rid||':account:'||u.account_id::text)
    AND (aid='' OR aid=u.account_id::text))
GROUP BY u.account_id`, args...)
	if e != nil {
		return nil, e
	}
	defer good.Close()
	for good.Next() {
		var id int64
		var v q.Live
		if e = good.Scan(&id, &v.N, &v.Slow, &v.Input, &v.Read, &v.First, &v.Tail); e != nil {
			return nil, e
		}
		t := get(id)
		t.N = v.N
		t.Slow = v.Slow
		t.Input = v.Input
		t.Read = v.Read
		t.First = v.First
		t.Tail = v.Tail
	}
	var out []q.Live
	for _, v := range stats {
		out = append(out, *v)
	}
	return out, good.Err()
}
