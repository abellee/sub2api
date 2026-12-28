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
 coalesce(1.0*sum(hit) FILTER(WHERE followup)/nullif(sum(tokens) FILTER(WHERE followup),0),0) cache,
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
SELECT group_id, account_id, model, coalesce(n,0),coalesce(followups,0),coalesce(cache,0),
 coalesce(first_n,0),coalesce(median_ms,0),coalesce(slow,0),coalesce(failed,0)
 FROM usage_stats FULL JOIN failures USING(group_id,account_id,model) WHERE coalesce(model,'')<>''`

type monitorPreferences struct {
	trials  map[scheduling.Source]*q.TrialPlan
	through int64
	groups  map[int64]map[int64]map[string]q.MonitorRating
}

func (b *QualityBridge) readPreferences(ctx context.Context, targets map[string]q.MonitorTarget, end int64) (*monitorPreferences, error) {
	var groups, accounts, sources, filter []int64
	seen := map[int64]bool{}
	for _, t := range targets {
		if !seen[t.Group] {
			filter = append(filter, t.Group)
			seen[t.Group] = true
		}
		for _, a := range t.Members {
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
	for rows.Next() {
		var e scheduling.Evidence
		if err = rows.Scan(&e.Group, &e.Account, &e.Model, &e.Outputs, &e.Followups, &e.Cache, &e.First, &e.MedianMS, &e.Slow, &e.Failed); err != nil {
			return nil, err
		}
		req.Accounts = append(req.Accounts, e)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if candidates := b.watch.candidates.Load(); candidates != nil {
		req.Trials = *candidates
	}
	return planPreferences(ctx, req), nil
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
	id := *group
	if parent := s.sources[id]; parent != 0 {
		id = parent
	}
	return s.ratings[id][model]
}

func ratingDelta(r q.MonitorRating, now int64) float64 {
	if r.Through == 0 || now-r.Through >= scheduling.Lifetime {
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
	best, winner := math.Inf(1), 0
	for i, item := range pool {
		a, busy := account(item)
		if a.Priority != first.Priority || rates.compare(first, a) != 0 || actions[a.ID] != "" || recovery.rank[a.ID] != 0 || busy > load+20 {
			continue
		}
		delta := ratingDelta(ratings[a.ID], now)
		varied = varied || delta != base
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
