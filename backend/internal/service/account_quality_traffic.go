package service

import (
	"context"
	"log/slog"
	"sort"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/lib/pq"
)

// Classify follow-ups across the whole group before selecting due accounts.
// A previous turn on a different (even no longer monitored) account counts.
// Attribute the tokens only to the account that served the current turn.
const monitorUsage = `WITH targets AS (
 SELECT *, CASE WHEN start_at=end_at THEN window_from WHEN window_end=0 THEN start_at ELSE least(start_at, window_from) END AS read_from
 FROM unnest($1::bigint[],$2::int[],$3::bigint[],$4::bigint[],$5::bigint[],$6::bigint[],$8::bigint[],$9::bigint[])
 AS t(account_id,idx,start_at,end_at,since,step,window_from,window_end)
), history AS (
 SELECT account_id,created_at,first_token_ms,input_tokens+cache_read_tokens+cache_creation_tokens AS tokens,cache_read_tokens AS hit,
 nullif(session_id,'') IS NOT NULL AND lag(created_at) OVER (PARTITION BY api_key_id,model,inbound_endpoint,session_id ORDER BY created_at,id)>=created_at-interval '30 minutes' AS followup
 FROM usage_logs WHERE group_id=$7
 AND created_at>=to_timestamp((SELECT min(read_from) FROM targets))-interval '30 minutes'
 AND created_at<to_timestamp((SELECT max(greatest(end_at,window_end)) FROM targets))
 AND inbound_endpoint IN ('/v1/responses','/v1/chat/completions') AND output_tokens>0 AND coalesce(image_count,0)=0 AND coalesce(video_count,0)=0
), minutes AS (
 SELECT idx, CASE WHEN created_at>=to_timestamp(greatest(start_at,since)) AND created_at<to_timestamp(end_at)
 THEN floor((extract(epoch from created_at)-start_at)/step)::int END AS bucket,
 created_at>=to_timestamp(window_from) AND created_at<to_timestamp(window_end) AS in_window,
 sum(tokens) FILTER(WHERE followup AND tokens>0 AND hit BETWEEN 0 AND tokens) total,
 sum(hit) FILTER(WHERE followup AND tokens>0 AND hit BETWEEN 0 AND tokens) cached,
 count(*) FILTER(WHERE followup AND tokens>0 AND hit BETWEEN 0 AND tokens) n,
 sum(first_token_ms) FILTER(WHERE first_token_ms>0) latency, count(*) FILTER(WHERE first_token_ms>0) first_n
 FROM history JOIN targets USING(account_id) WHERE created_at>=to_timestamp(read_from) AND created_at<to_timestamp(greatest(end_at,window_end)) GROUP BY idx,bucket,in_window,date_trunc('minute',created_at)
) SELECT idx,bucket,sum(n),count(total),coalesce(100.0*sum(cached)/sum(total),0),coalesce(max(100.0*cached/total),0),
 sum(first_n),count(latency),coalesce(sum(latency)/nullif(sum(first_n),0),0),coalesce(min(latency::numeric/nullif(first_n,0)),0),0,0
 FROM minutes WHERE bucket IS NOT NULL GROUP BY idx,bucket
 UNION ALL
 SELECT idx,-1,sum(n),0,coalesce(100.0*sum(cached)/sum(total),0),0,0,0,0,0,coalesce(sum(total),0),coalesce(sum(cached),0)
 FROM minutes WHERE in_window GROUP BY idx`

func (b *QualityBridge) readTraffic(ctx context.Context, group int64, requests []q.TrafficRequest, targets map[string]q.MonitorTarget) ([]q.TrafficReading, error) {
	readings := make([]q.TrafficReading, len(requests))
	var ids, indexes, starts, ends, since, steps, windowFrom, windowEnd []int64
	for i, r := range requests {
		readings[i] = q.TrafficReading{TrafficRequest: r, Rounds: make([]q.MonitorCache, (r.Through-r.From)/r.Step)}
		if r.WindowThrough > 0 {
			readings[i].Window = &q.MonitorCache{}
		}
		for _, m := range targets[r.Source].Members {
			ids = append(ids, m.ID)
			indexes = append(indexes, int64(i))
			starts = append(starts, r.From)
			ends = append(ends, r.Through)
			since = append(since, r.Since)
			steps = append(steps, r.Step)
			windowFrom = append(windowFrom, r.WindowFrom)
			windowEnd = append(windowEnd, r.WindowThrough)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := b.db.QueryContext(ctx, monitorUsage, pq.Array(ids), pq.Array(indexes), pq.Array(starts), pq.Array(ends), pq.Array(since), pq.Array(steps), group, pq.Array(windowFrom), pq.Array(windowEnd))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var i, j int
		var tokens, hits int64
		var c q.MonitorCache
		if err := rows.Scan(&i, &j, &c.Samples, &c.Minutes, &c.Rate, &c.Peak, &c.FirstSamples, &c.FirstMinutes, &c.FirstMS, &c.BestFirstMS, &tokens, &hits); err != nil {
			return nil, err
		}
		if j == -1 {
			readings[i].Window = &c
			readings[i].WindowTokens, readings[i].WindowHits = tokens, hits
		} else {
			readings[i].Rounds[j] = c
		}
	}
	return readings, rows.Err()
}

func (b *QualityBridge) collectTraffic(ctx context.Context, revision int64, requests []q.TrafficRequest, targets map[string]q.MonitorTarget) {
	groups := map[int64][]q.TrafficRequest{}
	for _, r := range requests {
		g := targets[r.Source].Group
		groups[g] = append(groups[g], r)
	}
	for g, list := range groups {
		if ctx.Err() != nil {
			return
		}
		sort.Slice(list, func(i, j int) bool {
			return targets[list[i].Source].Members[0].ID < targets[list[j].Source].Members[0].ID
		})
		readings, err := b.readTraffic(ctx, g, list, targets)
		if err == nil {
			_, err = b.exchangeMonitors(ctx, "monitor-traffic", q.TrafficBatch{Revision: revision, Readings: readings})
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("quality group traffic unavailable", "group", g, "error", err)
		}
	}
}
