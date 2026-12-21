package service

import (
	"context"
	"encoding/json"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/lib/pq"
)

// Each sync refreshes ten minutes of 30-second observations, including late attempts.
// Session identifiers never leave Postgres.
const qualityScope = `CASE WHEN model IS DISTINCT FROM $1 THEN 3 WHEN inbound_endpoint<>$2 THEN 2
 WHEN group_id IS DISTINCT FROM $3 THEN 1 ELSE 0 END`
const qualityErrors = `SELECT coalesce(account_id,0),coalesce(error_owner,''),coalesce(error_phase,''),coalesce(error_type,''),
 coalesce(upstream_status_code,0),coalesce(is_business_limited,false),status_code,
 coalesce(jsonb_path_query_first(upstream_errors,'$[*].failover_result')->'attempts','[]'::jsonb),
 floor(extract(epoch from created_at)/30)::bigint*30,` + qualityScope + `
 FROM ops_error_logs WHERE inbound_endpoint in ('/v1/responses','/v1/chat/completions') AND stream
 AND created_at>=to_timestamp($4)-interval '10 minutes' AND created_at<to_timestamp($4)
 AND (account_id=ANY($5::bigint[]) OR (account_id IS NULL AND group_id=$3 AND model=$1 AND inbound_endpoint=$2)
 OR jsonb_path_exists(upstream_errors,'$[*].failover_result.attempts[*]'))`

const qualityUsage = `WITH events AS (
 SELECT api_key_id,client_request_id,status_code,jsonb_path_query_first(upstream_errors,'$[*].failover_result') f
 FROM ops_error_logs WHERE stream AND inbound_endpoint IN ('/v1/responses','/v1/chat/completions')
 AND created_at>=to_timestamp($4)-interval '65 minutes' AND created_at<to_timestamp($4)+interval '5 minutes'
 AND client_request_id IS NOT NULL AND client_request_id<>''
), blocked AS (
 SELECT api_key_id,'client:'||client_request_id rid,coalesce(a->>'account_id','') aid
 FROM events LEFT JOIN LATERAL jsonb_array_elements(NULLIF(f->'attempts','null'::jsonb)) a ON true
 WHERE a->>'result'<>'success' OR a IS NULL OR status_code=499
), recent AS (
 SELECT u.account_id, u.created_at, u.id, u.request_id, u.api_key_id, u.group_id, u.model, u.inbound_endpoint, u.session_id,
 u.first_token_ms AS ttft, u.duration_ms AS elapsed_ms,
 floor(extract(epoch from u.created_at)/30)::bigint*30 AS bucket, ` + qualityScope + ` AS src,
 input_tokens+cache_read_tokens+cache_creation_tokens AS tokens,cache_read_tokens AS hit,
 CASE WHEN duration_ms>first_token_ms AND output_tokens>=16 THEN 1000.0*(output_tokens-1)/(duration_ms-first_token_ms) END AS speed,
 lower(coalesce(reasoning_effort,'')) effort
 FROM usage_logs u
 WHERE account_id=ANY($5::bigint[]) AND stream AND model=$1 AND group_id=$3 AND inbound_endpoint=$2
 AND inbound_endpoint IN ('/v1/responses','/v1/chat/completions') AND created_at>=to_timestamp($4)-interval '40 minutes'
 AND created_at<to_timestamp($4) AND coalesce(image_count,0)=0 AND coalesce(video_count,0)=0 AND output_tokens>0 AND first_token_ms>0
), rejected AS (
 SELECT DISTINCT u.id AS rejected_id
 FROM blocked b JOIN recent u ON b.api_key_id=u.api_key_id
 AND (u.request_id=b.rid OR u.request_id=b.rid||':account:'||u.account_id::text)
 AND (b.aid='' OR b.aid=u.account_id::text)
), paired AS (
 SELECT recent.*, rejected_id IS NULL AS valid, nullif(session_id,'') IS NOT NULL AND lag(created_at) OVER conversation >= created_at-interval '30 minutes' AS followup,
 lag(CASE WHEN rejected_id IS NULL THEN tokens END) OVER conversation AS previous_tokens
 FROM recent LEFT JOIN rejected ON rejected_id=id
 WINDOW conversation AS (PARTITION BY account_id,api_key_id,group_id,model,inbound_endpoint,session_id ORDER BY created_at,id)
), measured AS (
 SELECT *, (tokens BETWEEN $6::int/2 AND $6::int*2 AND (lower($7::text)='' OR effort=lower($7::text))) compatible,
 CASE WHEN followup AND tokens>0 AND hit BETWEEN 0 AND tokens THEN 100::float8*hit/tokens END AS cache_rate,
 CASE WHEN followup AND previous_tokens BETWEEN 1 AND tokens AND hit BETWEEN 0 AND tokens
   THEN 100::float8*least(hit,previous_tokens)/previous_tokens END AS reuse
 FROM paired WHERE valid AND created_at>=to_timestamp($4)-interval '10 minutes'
)
SELECT account_id,bucket,src,count(*),count(*) FILTER(WHERE ttft>30000),
 coalesce(sum(tokens) FILTER(WHERE followup),0),coalesce(sum(hit) FILTER(WHERE followup),0),count(*) FILTER(WHERE followup),
 percentile_disc(.5) WITHIN GROUP(ORDER BY ttft), percentile_disc(.95) WITHIN GROUP(ORDER BY ttft),
 count(speed),coalesce(percentile_disc(.5) WITHIN GROUP(ORDER BY speed),0),
 count(*) FILTER(WHERE compatible AND hit=0),
 coalesce(percentile_disc(.5) WITHIN GROUP(ORDER BY ttft) FILTER(WHERE compatible AND hit=0),0),
 coalesce(percentile_disc(.95) WITHIN GROUP(ORDER BY ttft) FILTER(WHERE compatible AND hit=0),0),
 count(*) FILTER(WHERE compatible AND hit>0),
 coalesce(percentile_disc(.5) WITHIN GROUP(ORDER BY ttft) FILTER(WHERE compatible AND hit>0),0),
 coalesce(percentile_disc(.95) WITHIN GROUP(ORDER BY ttft) FILTER(WHERE compatible AND hit>0),0),
 count(reuse),coalesce(sum(reuse),0),
 min(ttft),max(ttft),coalesce(min(speed),0),coalesce(max(speed),0),
 count(cache_rate),coalesce(min(cache_rate),0),coalesce(max(cache_rate),0),
 coalesce(min(reuse),0),coalesce(max(reuse),0),
 count(*) FILTER(WHERE elapsed_ms>0),coalesce(avg(elapsed_ms) FILTER(WHERE elapsed_ms>0),0)
FROM measured GROUP BY account_id,bucket,src`

func (b *QualityBridge) observe(ctx context.Context, p q.Plan, end int64, ids []int64) ([]q.Live, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ep := "/v1/responses"
	if p.Protocol == "chat" {
		ep = "/v1/chat/completions"
	}
	allowed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	type key struct {
		id, bucket int64
		source     int
	}
	stats := map[key]*q.Live{}
	get := func(id, bucket int64, source int) *q.Live {
		if !allowed[id] && (id != 0 || source != 0) {
			return &q.Live{}
		}
		k := key{id, bucket, source}
		if stats[k] == nil {
			stats[k] = &q.Live{Point: q.Point{Group: p.Group, Account: id, Model: p.Model, Protocol: p.Protocol}, Bucket: bucket, Source: source, Classified: true}
		}
		return stats[k]
	}
	args := []any{p.Model, ep, p.Group, end, pq.Array(ids)}
	rows, err := b.db.QueryContext(ctx, qualityErrors, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, bucket int64
		var owner, phase, kind string
		var code, status, source int
		var limited bool
		var attempts []AccountFailoverAttempt
		var raw []byte
		if err = rows.Scan(&id, &owner, &phase, &kind, &code, &limited, &status, &raw, &bucket, &source); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &attempts); err != nil {
			return nil, err
		}
		if len(attempts) == 0 {
			if id == 0 && owner == "provider" {
				owner = ""
			}
			get(id, bucket, source).CountAttempt(owner, phase, kind, code, limited, status == 499)
			continue
		}
		countQualityAttempts(attempts, status, owner, phase, kind, limited, func(id int64) *q.Live { return get(id, bucket, source) })
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	good, err := b.db.QueryContext(ctx, qualityUsage, append(args, p.Tokens, p.Effort)...)
	if err != nil {
		return nil, err
	}
	defer good.Close()
	for good.Next() {
		var v q.Live
		var span q.Variation
		if err = good.Scan(&v.Account, &v.Bucket, &v.Source, &v.N, &v.Slow, &v.Input, &v.Read, &v.Followups,
			&v.First, &v.Tail, &v.SpeedN, &v.Speed, &v.Cold.N, &v.Cold.First, &v.Cold.Tail,
			&v.Warm.N, &v.Warm.First, &v.Warm.Tail, &v.ReuseSamples, &v.ReuseSum,
			&span.First.Min, &span.First.Max, &span.Speed.Min, &span.Speed.Max,
			&span.Cache.N, &span.Cache.Min, &span.Cache.Max, &span.Reuse.Min, &span.Reuse.Max, &v.DurationN, &v.Duration); err != nil {
			return nil, err
		}
		t := get(v.Account, v.Bucket, v.Source)
		if v.Source == 0 {
			span.First.N, span.Speed.N, span.Reuse.N = v.N, v.SpeedN, v.ReuseSamples
			t.Variation = &span
		}
		t.N, t.Slow, t.Input, t.Read, t.Followups = v.N, v.Slow, v.Input, v.Read, v.Followups
		t.DurationN, t.Duration = v.DurationN, v.Duration
		t.ReuseSamples, t.ReuseSum = v.ReuseSamples, v.ReuseSum
		t.First, t.Tail, t.SpeedN, t.Speed, t.Cold, t.Warm = v.First, v.Tail, v.SpeedN, v.Speed, v.Cold, v.Warm
	}
	out := make([]q.Live, 0, len(stats))
	for _, v := range stats {
		out = append(out, *v)
	}
	return out, good.Err()
}
