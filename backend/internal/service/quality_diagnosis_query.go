package service

import (
	"context"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
)

// Count terminal requests, not upstream attempts. A recovered failure can have
// both an error trace and usage, and a canceled request can still be billed.
const qualityDiagnosisSQL = `WITH events AS (
 SELECT DISTINCT ON (api_key_id,coalesce(nullif(client_request_id,''),'#'||id::text))
  api_key_id,'client:'||nullif(client_request_id,'') AS rid,created_at,user_id,account_id,model,inbound_endpoint,stream,
  status_code,upstream_status_code,error_owner,error_type,error_phase,is_business_limited,
  jsonb_path_query_first(upstream_errors,'$[*].failover_result') AS outcome
 FROM ops_error_logs
 WHERE group_id=$1 AND inbound_endpoint IN ('/v1/responses','/v1/chat/completions')
 AND created_at >= $2::timestamptz-interval '30 minutes' AND created_at < $3
 ORDER BY api_key_id,coalesce(nullif(client_request_id,''),'#'||id::text),created_at DESC,id DESC
), outcomes AS (
 SELECT *,coalesce(nullif(outcome->>'final_account_id','')::bigint,
    (outcome->'attempts'->-1->>'account_id')::bigint,account_id) AS final_id,
 CASE WHEN status_code=499 OR outcome->>'result'='canceled' THEN 'cancel'
      WHEN coalesce(outcome->>'result',outcome->'attempts'->-1->>'result')='success' THEN 'recovered'
      ELSE 'error' END AS result
 FROM events
), successful AS (
 SELECT DISTINCT ON (u.api_key_id, normalized.rid)
    normalized.rid,u.id,u.created_at,u.account_id,u.user_id,u.api_key_id,u.model,u.inbound_endpoint,u.stream,u.session_id,
    input_tokens::bigint+cache_creation_tokens+cache_read_tokens AS tokens,cache_read_tokens AS hit,
    CASE WHEN u.stream AND first_token_ms>0 THEN first_token_ms END AS ttft,
    e.result IS NOT NULL AS recovered
 FROM usage_logs u
 CROSS JOIN LATERAL (SELECT coalesce(regexp_replace(nullif(u.request_id,''),':account:[0-9]+$',''),'#'||u.id::text) AS rid) normalized
 LEFT JOIN outcomes e ON e.api_key_id=u.api_key_id AND e.rid=normalized.rid
 WHERE u.group_id=$1 AND u.inbound_endpoint IN ('/v1/responses','/v1/chat/completions')
 AND u.created_at >= $2::timestamptz-interval '30 minutes' AND u.created_at < $3
 AND coalesce(image_count,0)=0 AND coalesce(video_count,0)=0 AND output_tokens>0
 AND (e.result IS NULL OR (e.result='recovered' AND (e.final_id IS NULL OR e.final_id=u.account_id)))
 ORDER BY u.api_key_id,normalized.rid,u.created_at DESC,u.id DESC
), paired AS (
 SELECT *,lag(created_at) OVER conversation AS previous_at,lag(account_id) OVER conversation AS previous_account
 FROM successful u
 WINDOW conversation AS (PARTITION BY u.user_id,u.api_key_id,u.model,u.inbound_endpoint,u.session_id ORDER BY u.created_at,u.id)
), measured AS (
 SELECT *,nullif(session_id,'') IS NOT NULL AND coalesce(previous_at >= created_at-interval '30 minutes',false) AS followup
 FROM paired WHERE created_at >= $2
)
SELECT coalesce(account_id,0),coalesce(user_id,0),coalesce(model,''),inbound_endpoint,coalesce(stream,false),
 CASE WHEN tokens<2048 THEN 1 WHEN tokens<8192 THEN 2 WHEN tokens<32768 THEN 3 ELSE 4 END,
 coalesce(hit>0,false),count(*),count(ttft),coalesce(sum(ttft),0),
 coalesce(sum(tokens),0),coalesce(sum(hit),0),coalesce(sum(tokens) FILTER(WHERE followup),0),
 coalesce(sum(hit) FILTER(WHERE followup),0),count(*) FILTER(WHERE followup),
 count(*) FILTER(WHERE followup AND previous_account<>account_id),count(*) FILTER(WHERE nullif(session_id,'') IS NULL),
 CASE WHEN recovered THEN 'recovered' ELSE 'ok' END,'','','',0,false
 FROM measured GROUP BY 1,2,3,4,5,6,7,18,followup
UNION ALL
SELECT coalesce(final_id,0),coalesce(user_id,0),coalesce(model,''),inbound_endpoint,coalesce(stream,false),0,false,
 count(*),0,0,0,0,0,0,0,0,0,result,coalesce(error_owner,''),coalesce(error_phase,''),coalesce(error_type,''),
 coalesce(nullif(upstream_status_code,0),status_code,0),coalesce(is_business_limited,false)
 FROM outcomes e WHERE created_at >= $2
 AND (result<>'recovered' OR NOT EXISTS (SELECT 1 FROM successful u WHERE u.api_key_id=e.api_key_id AND u.rid=e.rid))
 GROUP BY 1,2,3,4,5,18,19,20,21,22,23
LIMIT 50001`

func (b *QualityBridge) DiagnoseGroup(ctx context.Context, in DiagnosisRequest) (*GroupDiagnosis, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Second)
	rows, err := b.db.QueryContext(ctx, qualityDiagnosisSQL, in.Group, end.Add(-time.Duration(in.Minutes)*time.Minute), end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var samples []diagnosisSample
	for rows.Next() {
		var s diagnosisSample
		var result, owner, phase, kind string
		var code int
		var limited bool
		if err = rows.Scan(&s.account, &s.user, &s.model, &s.endpoint, &s.stream, &s.length, &s.warm, &s.count, &s.timed, &s.elapsed, &s.tokens, &s.hit, &s.followTokens, &s.followHit, &s.follow, &s.switched, &s.noSession, &result, &owner, &phase, &kind, &code, &limited); err != nil {
			return nil, err
		}
		if result == "error" {
			result = q.Cause(owner, phase, kind, code, limited, false)
		}
		s.result = result
		samples = append(samples, s)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(samples) > 50000 {
		return nil, ErrDiagnosisTooLarge
	}
	return diagnose(in, end.Unix(), samples), nil
}
