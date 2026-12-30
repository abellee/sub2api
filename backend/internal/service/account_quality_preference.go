package service

import (
	"context"
	"log/slog"
	"maps"
	"math"
	"math/rand/v2"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/scheduling"
	"github.com/lib/pq"
)

// Use completed minutes. History before the scoring window is only used to
// identify follow-ups. No session identifiers or error bodies leave Postgres.
const monitorPreferencesSQL = `WITH targets AS (
 SELECT * FROM unnest($1::bigint[],$2::bigint[],$3::bigint[]) t(group_id,account_id,source_id)
), recent AS (
 SELECT u.group_id,u.account_id,t.source_id,u.model,u.api_key_id,u.inbound_endpoint,u.created_at,u.id,u.first_token_ms,
 coalesce('client:'||nullif(u.session_id,''),'route:'||nullif(u.quality_session_hash,'')) sk,
 u.input_tokens+u.cache_read_tokens+u.cache_creation_tokens tokens,u.cache_read_tokens hit
 FROM usage_logs u LEFT JOIN targets t USING(group_id,account_id)
 WHERE u.group_id=ANY($5::bigint[]) AND u.created_at>=to_timestamp($4)-interval '60 minutes'
 AND u.created_at<to_timestamp($4) AND ` + monitorTextUsage + `
), turns AS (
 SELECT *,sk IS NOT NULL AND lag(created_at) OVER w >= created_at-interval '30 minutes'
 AND lag(source_id) OVER w=source_id AND tokens>0 AND hit BETWEEN 0 AND tokens AS followup
 FROM recent WINDOW w AS (PARTITION BY group_id,api_key_id,model,inbound_endpoint,sk ORDER BY created_at,id)
), usage_stats AS (
 SELECT group_id,account_id,model,count(*) n,count(*) FILTER(WHERE followup) followups,
 coalesce(sum(hit) FILTER(WHERE followup),0) hits, coalesce(sum(tokens) FILTER(WHERE followup),0) inputs,
 count(*) FILTER(WHERE first_token_ms>0) first_n,
 coalesce(percentile_disc(.5) WITHIN GROUP (ORDER BY first_token_ms) FILTER(WHERE first_token_ms>0),0) median_ms,
 count(*) FILTER(WHERE first_token_ms>15000) slow
 FROM turns WHERE source_id IS NOT NULL AND created_at>=to_timestamp($4)-interval '30 minutes'
 GROUP BY group_id,account_id,model
), errors AS (
 SELECT e.id,e.group_id,e.model,coalesce((a->>'account_id')::bigint,e.account_id) account_id,
 coalesce((a->>'status_code')::int,(a->>'upstream_status_code')::int,e.upstream_status_code) code
 FROM ops_error_logs e LEFT JOIN LATERAL jsonb_array_elements(coalesce(
 nullif(jsonb_path_query_first(e.upstream_errors,'$[*].failover_result.attempts'),'null'::jsonb),
 nullif(e.upstream_errors,'null'::jsonb))) a ON true
 WHERE e.group_id=ANY($5::bigint[]) AND e.created_at>=to_timestamp($4)-interval '30 minutes' AND e.created_at<to_timestamp($4)
 AND e.inbound_endpoint IN ('/v1/responses','/v1/chat/completions') AND e.error_phase='upstream'
 AND e.error_owner='provider' AND e.status_code<>499 AND NOT coalesce(e.is_business_limited,false)
 AND coalesce(a->>'result','') NOT IN ('success','canceled')
), failures AS (
 SELECT group_id,account_id,model,count(distinct id) failed FROM errors JOIN targets USING(group_id,account_id)
 WHERE code=429 OR code BETWEEN 500 AND 599 GROUP BY group_id,account_id,model
)
SELECT group_id, account_id, model, coalesce(n,0),coalesce(followups,0),coalesce(hits,0),coalesce(inputs,0),
 coalesce(first_n,0),coalesce(median_ms,0),coalesce(slow,0),coalesce(failed,0)
 FROM usage_stats FULL JOIN failures USING(group_id,account_id,model) WHERE coalesce(model,'')<>''`

type monitorPreferences struct {
	cacheRates map[scheduling.Key]float64
	trials     map[scheduling.Source]*q.TrialPlan
	through    int64
	groups     map[int64]map[int64]map[string]q.MonitorRating
}

func (b *QualityBridge) readPreferences(ctx context.Context, targets map[string]q.MonitorTarget, end int64) (*monitorPreferences, error) {
	var groups, accounts, sources, filter []int64
	seen := map[int64]bool{}
	monitored := make(map[scheduling.Source]*q.MonitorTarget)
	for _, t := range targets {
		if !seen[t.Group] {
			filter = append(filter, t.Group)
			seen[t.Group] = true
		}
		for _, a := range t.Members {
			monitored[scheduling.Source{Group: t.Group, ID: a.ID}] = &t
			groups = append(groups, t.Group)
			accounts = append(accounts, a.ID)
			sources = append(sources, t.Members[0].ID)
		}
	}
	rows, err := b.db.QueryContext(ctx, monitorPreferencesSQL, pq.Array(groups), pq.Array(accounts), pq.Array(sources), end, pq.Array(filter))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	req := scheduling.Request{Version: scheduling.Version, Through: end}
	totals := make(map[scheduling.Key]*sourceCacheTotals)
	for rows.Next() {
		var e scheduling.Evidence
		var hits, inputs int64
		if err = rows.Scan(&e.Group, &e.Account, &e.Model, &e.Outputs, &e.Followups, &hits, &inputs, &e.First, &e.MedianMS, &e.Slow, &e.Failed); err != nil {
			return nil, err
		}
		target := monitored[scheduling.Source{Group: e.Group, ID: e.Account}]
		key := scheduling.Key{Group: e.Group, Account: target.Members[0].ID, Model: e.Model}
		if totals[key] == nil {
			totals[key] = &sourceCacheTotals{target: *target, indices: make(map[int64]int)}
		}
		c := totals[key]
		c.samples += e.Followups
		c.inputs += inputs
		c.hits += hits
		c.indices[e.Account] = len(req.Accounts)
		e.Followups = 0
		req.Accounts = append(req.Accounts, e)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if candidates := b.watch.candidates.Load(); candidates != nil {
		req.Trials = *candidates
	}
	return planSourcePreferences(ctx, req, totals, b.watch.preferences.Load()), nil
}

type sourceCacheTotals struct {
	target       q.MonitorTarget
	indices      map[int64]int
	samples      int
	hits, inputs int64
}

// Pool only cache evidence, keeping latency and failures per account.
// Use completed 30-minute windows and move a quarter of the way to each
// new reading. A missing or expired observation starts a fresh series.
func planSourcePreferences(ctx context.Context, req scheduling.Request, totals map[scheduling.Key]*sourceCacheTotals, previous *monitorPreferences) *monitorPreferences {
	rates := make(map[scheduling.Key]float64)
	for key, c := range totals {
		minimum := c.target.Plan.TimedCache.MinSamples
		if minimum == 0 {
			minimum = 20
		}
		if c.samples < minimum || c.inputs == 0 {
			continue
		}
		rate := float64(c.hits) / float64(c.inputs)
		if previous != nil && req.Through-previous.through < scheduling.Lifetime {
			if old, ok := previous.cacheRates[key]; ok {
				rate = .75*old + .25*rate
			}
		}
		rates[key] = rate
		for _, a := range c.target.Members {
			i, exists := c.indices[a.ID]
			if !exists {
				i = len(req.Accounts)
				req.Accounts = append(req.Accounts, scheduling.Evidence{Key: scheduling.Key{Group: key.Group, Account: a.ID, Model: key.Model}})
			}
			req.Accounts[i].Cache, req.Accounts[i].Followups = rate, c.samples
		}
	}
	p := planPreferences(ctx, req)
	p.cacheRates = rates
	for key := range rates {
		for _, a := range totals[key].target.Members {
			models := p.groups[key.Group][a.ID]
			r := models[key.Model]
			r.SourceID = key.Account
			models[key.Model] = r
		}
	}
	return p
}

func (b *QualityBridge) attachPreferences(ctx context.Context, targets map[string]q.MonitorTarget) {
	if len(targets) == 0 {
		return
	}
	end := time.Now().Unix() / 60 * 60
	if p := b.watch.preferences.Load(); p != nil {
		if end-p.through < scheduling.Lifetime {
			for key, t := range targets {
				if len(t.Members) > 0 {
					t.TrialPlan = p.trials[scheduling.Source{Group: t.Group, ID: t.Members[0].ID}]
					targets[key] = t
				}
				for i, a := range t.Members {
					t.Members[i].Ratings = p.groups[t.Group][a.ID]
				}
			}
		}
		if p.through >= end {
			return
		}
	}
	if !b.watch.scoring.CompareAndSwap(false, true) {
		return
	}
	// History attachment replaces map entries after this call.
	targets = maps.Clone(targets)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer b.watch.scoring.Store(false)
		read, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		p, err := b.readPreferences(read, targets, end)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("group quality scores unavailable", "error", err)
			}
			return
		}
		b.watch.preferences.Store(p)
	}()
}

func (g *OpenAIGatewayService) monitorRatings(group *int64, model string) map[int64]q.MonitorRating {
	if g == nil || group == nil {
		return nil
	}
	s := g.monitors.Load()
	if s == nil {
		return nil
	}
	if local, monitored := s.ratings[*group]; monitored {
		return local[model]
	}
	return s.ratings[s.sources[*group]][model]
}

func currentMonitorRating(r q.MonitorRating, now int64) bool {
	return r.Through > 0 && now-r.Through < scheduling.Lifetime
}

func ratingDelta(r q.MonitorRating, now int64) float64 {
	if !currentMonitorRating(r, now) {
		return 0
	}
	if r.Bias != nil {
		return *r.Bias
	}
	return (r.Score - 70) / 100
}

// Called after sticky selection and restriction sorting. Only promote a peer
// in the leading normal tier, with the same admin priority and cost preference.
func preferMonitorAccount[T any](pool []T, account func(T) (*Account, int), ratings map[int64]q.MonitorRating, actions map[int64]string, recovery errorRouting, rates openAILegacyUpstreamRateOrder) {
	if len(pool) < 2 || len(ratings) == 0 {
		return
	}
	first, load := account(pool[0])
	if actions[first.ID] != "" || recovery.rank[first.ID] != 0 {
		return
	}
	now := time.Now().Unix()
	base := ratingDelta(ratings[first.ID], now)
	varied := false
	seen := make(map[int64]bool)
	best, winner := math.Inf(1), 0
	for i, item := range pool {
		a, busy := account(item)
		if recovery.oauthFirst && first.IsOpenAIOAuth() != a.IsOpenAIOAuth() {
			continue
		}
		if a.Priority != first.Priority || rates.compare(first, a) != 0 || actions[a.ID] != "" || recovery.rank[a.ID] != 0 || busy > load+20 {
			continue
		}
		rating := ratings[a.ID]
		if rating.SourceID != 0 && currentMonitorRating(rating, now) {
			// One draw per source, using its first eligible (least busy) peer.
			if seen[rating.SourceID] {
				continue
			}
			seen[rating.SourceID] = true
		}
		delta := ratingDelta(rating, now)
		varied = varied || delta != base || len(seen) > 1
		// An exponential race gives 20 extra points about 2.7 times the share.
		draw := rand.ExpFloat64() * math.Exp(-5*delta)
		if draw < best {
			best, winner = draw, i
		}
	}
	if varied && winner != 0 {
		pool[0], pool[winner] = pool[winner], pool[0]
	}
}

func monitorAccountLoad(a *Account) (*Account, int) { return a, 0 }
