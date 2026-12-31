package service

import (
	"context"
	"log/slog"
	"sort"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/lib/pq"
)

const monitorTextUsage = `u.inbound_endpoint IN ('/v1/responses','/v1/chat/completions') AND u.output_tokens>0 AND coalesce(u.image_count,0)=0 AND coalesce(u.video_count,0)=0`

// The account window only needs new requests. Do not rescan the session
// history for it or send more than one window per account to qualityd.
const monitorAccountFirst = `WITH targets AS (
 SELECT * FROM unnest($1::bigint[],$2::int[],$3::bigint[],$4::bigint[]) t(account_id,idx,start_at,end_at)
), recent AS (
 SELECT t.idx,u.account_id,u.first_token_ms,
 row_number() OVER (PARTITION BY u.account_id ORDER BY u.created_at DESC,u.id DESC) AS pos
 FROM usage_logs u JOIN targets t USING(account_id)
 WHERE u.group_id=$5 AND u.created_at>=to_timestamp((SELECT min(start_at) FROM targets))
 AND u.created_at<to_timestamp((SELECT max(end_at) FROM targets))
 AND u.created_at>=to_timestamp(t.start_at) AND u.created_at<to_timestamp(t.end_at)
 AND u.first_token_ms>0 AND ` + monitorTextUsage + `
) SELECT idx,account_id,array_agg(first_token_ms ORDER BY pos DESC) FROM recent
 WHERE pos<=$6 GROUP BY idx,account_id`

// Keep the whole group's ordering, including turns on providers outside this batch.
// A transfer starts a new cache chain. Clones of one source share its chain.
const monitorUsage = `WITH targets AS (
 SELECT *, least(CASE WHEN $11::bigint>0 THEN $10::bigint END,
 CASE WHEN start_at=end_at THEN CASE WHEN window_end>0 THEN window_from END WHEN window_end=0 THEN start_at ELSE least(start_at, window_from) END) AS read_from
 FROM unnest($1::bigint[],$2::int[],$3::bigint[],$4::bigint[],$5::bigint[],$6::bigint[],$8::bigint[],$9::bigint[])
 AS t(account_id,idx,start_at,end_at,since,step,window_from,window_end)
), requests AS (
 SELECT u.id,u.api_key_id,u.model,u.inbound_endpoint,u.created_at,u.first_token_ms,t.*,
 coalesce('client:'||nullif(u.session_id,''),'route:'||nullif(u.quality_session_hash,'')) AS session_key,
 u.input_tokens+u.cache_read_tokens+u.cache_creation_tokens AS tokens,u.cache_read_tokens AS hit
 FROM usage_logs u LEFT JOIN targets t USING(account_id) WHERE u.group_id=$7
 AND created_at>=to_timestamp((SELECT min(read_from) FROM targets))-interval '30 minutes'
 AND created_at<to_timestamp((SELECT max(greatest(end_at,window_end,$11::bigint)) FROM targets))
 AND ` + monitorTextUsage + `
), history AS (
 SELECT *,session_key IS NOT NULL AND lag(created_at) OVER conversation >= created_at-interval '30 minutes' AS continued,
 lag(idx) OVER conversation IS NOT DISTINCT FROM idx AS same_source
 FROM requests WINDOW conversation AS (PARTITION BY api_key_id,model,inbound_endpoint,session_key ORDER BY created_at,id)
), measured AS (
 SELECT *, continued AND same_source AND tokens>0 AND hit BETWEEN 0 AND tokens AS valid,
 created_at>=to_timestamp(window_from) AND created_at<to_timestamp(window_end) AS in_window
 FROM history WHERE idx IS NOT NULL AND created_at>=to_timestamp(read_from) AND created_at<to_timestamp(greatest(end_at,window_end,$11))
), minutes AS (
 SELECT idx, CASE WHEN created_at>=to_timestamp(greatest(start_at,since)) AND created_at<to_timestamp(end_at)
 THEN floor((extract(epoch from created_at)-start_at)/step)::int END AS bucket,
 in_window,
 sum(tokens) FILTER(WHERE valid) total,
 sum(hit) FILTER(WHERE valid) cached,
 count(*) FILTER(WHERE valid) n,
 sum(first_token_ms) FILTER(WHERE first_token_ms>0) latency, count(*) FILTER(WHERE first_token_ms>0) first_n,
 count(*) FILTER(WHERE continued AND NOT same_source) switched, count(*) FILTER(WHERE session_key IS NULL) unidentified
 FROM measured GROUP BY idx,bucket,in_window,date_trunc('minute',created_at)
), misses AS (
 SELECT DISTINCT ON (idx) idx,sum(tokens-hit) AS largest,sum(tokens) AS largest_tokens,count(*) AS largest_samples
 FROM measured WHERE valid AND in_window
 GROUP BY idx,api_key_id,model,inbound_endpoint,session_key
 ORDER BY idx,largest DESC
) SELECT idx,bucket,sum(n),count(total),coalesce(100.0*sum(cached)/sum(total),0),coalesce(max(100.0*cached/total),0),
 sum(first_n),count(latency),coalesce(sum(latency)/nullif(sum(first_n),0),0),coalesce(min(latency::numeric/nullif(first_n,0)),0),0,0,0,0,0,0,0,0
 FROM minutes WHERE bucket IS NOT NULL GROUP BY idx,bucket
 UNION ALL
 SELECT idx,-1,sum(n),0,coalesce(100.0*sum(cached)/sum(total),0),0,sum(first_n),0,coalesce(sum(latency)/nullif(sum(first_n),0),0),0,coalesce(sum(total),0),coalesce(sum(cached),0),sum(switched),sum(unidentified),coalesce(max(largest),0),coalesce(max(largest_tokens),0),coalesce(max(largest_samples),0),0
 FROM minutes LEFT JOIN misses USING(idx) WHERE in_window GROUP BY idx
 UNION ALL
 SELECT idx,-2,count(*) FILTER(WHERE valid),0,0,0,count(*) FILTER(WHERE first_token_ms>0),0,
 coalesce(sum(first_token_ms) FILTER(WHERE first_token_ms>0),0),0,
 coalesce(sum(tokens) FILTER(WHERE valid),0),coalesce(sum(hit) FILTER(WHERE valid),0),0,0,0,0,0,account_id
 FROM measured WHERE $11>0 AND created_at>=to_timestamp($10) AND created_at<to_timestamp($11)
 GROUP BY idx,account_id`

func (b *QualityBridge) readTraffic(ctx context.Context, group int64, requests []q.TrafficRequest, targets map[string]q.MonitorTarget) ([]q.TrafficReading, error) {
	readings := make([]q.TrafficReading, len(requests))
	var groupFrom, groupThrough int64
	for _, r := range requests {
		if r.GroupThrough > 0 {
			groupFrom, groupThrough = r.GroupFrom, r.GroupThrough
			break
		}
	}
	// A newly added source can be due while its peers already have this minute.
	// Include those peers in the same query, without advancing their cursors.
	if groupThrough > 0 {
		included := make(map[string]bool, len(requests))
		for _, r := range requests {
			included[r.Source] = true
		}
		for source, t := range targets {
			if t.Group == group && !included[source] {
				requests = append(requests, q.TrafficRequest{Source: source, Step: 60})
			}
		}
	}
	var ids, indexes, starts, ends, since, steps, windowFrom, windowEnd []int64
	var firstIDs, firstIndexes, firstStarts, firstEnds []int64
	for i, r := range requests {
		if i < len(readings) {
			readings[i] = q.TrafficReading{TrafficRequest: r, Rounds: make([]q.MonitorCache, (r.Through-r.From)/r.Step)}
			if r.WindowThrough > 0 {
				readings[i].Window = &q.MonitorCache{}
			}
		}
		for _, m := range targets[r.Source].Members {
			if r.AccountThrough > r.AccountFrom {
				firstIDs = append(firstIDs, m.ID)
				firstIndexes = append(firstIndexes, int64(i))
				firstStarts = append(firstStarts, r.AccountStart(m.ID))
				firstEnds = append(firstEnds, r.AccountThrough)
			}
			if groupThrough == 0 && r.From == r.Through && r.WindowThrough == 0 {
				continue
			}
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
	if len(firstIDs) > 0 {
		rows, err := b.db.QueryContext(ctx, monitorAccountFirst, pq.Array(firstIDs), pq.Array(firstIndexes), pq.Array(firstStarts), pq.Array(firstEnds), group, q.AccountFirstSamples)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var i int
			var id int64
			var ms pq.Int64Array
			if err := rows.Scan(&i, &id, &ms); err != nil {
				return nil, err
			}
			if readings[i].AccountMS == nil {
				readings[i].AccountMS = map[int64][]int64{}
			}
			readings[i].AccountMS[id] = ms
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return readings, nil
	}
	rows, err := b.db.QueryContext(ctx, monitorUsage, pq.Array(ids), pq.Array(indexes), pq.Array(starts), pq.Array(ends), pq.Array(since), pq.Array(steps), group, pq.Array(windowFrom), pq.Array(windowEnd), groupFrom, groupThrough)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var total trafficTotals
	sources := make([]trafficTotals, len(requests))
	for rows.Next() {
		var i, j int
		var account int64
		var tokens, hits, largest, largestTokens int64
		var largestSamples int
		var switched, unidentified int
		var c q.MonitorCache
		if err := rows.Scan(&i, &j, &c.Samples, &c.Minutes, &c.Rate, &c.Peak, &c.FirstSamples, &c.FirstMinutes, &c.FirstMS, &c.BestFirstMS, &tokens, &hits, &switched, &unidentified, &largest, &largestTokens, &largestSamples, &account); err != nil {
			return nil, err
		}
		if j == -2 {
			total.add(c, tokens, hits)
			src := &sources[i]
			src.add(c, tokens, hits)
			if c.FirstSamples > 0 {
				if src.firstByAccount == nil {
					src.firstByAccount = map[int64]float64{}
				}
				src.firstByAccount[account] = c.FirstMS / float64(c.FirstSamples)
			}
		} else if j == -1 {
			readings[i].LargestMiss = largest
			readings[i].LargestTokens, readings[i].LargestSamples = largestTokens, largestSamples
			readings[i].Window = &c
			readings[i].WindowTokens, readings[i].WindowHits = tokens, hits
			readings[i].Switched, readings[i].Unidentified = switched, unidentified
		} else {
			readings[i].Rounds[j] = c
		}
	}
	for i := range readings {
		if readings[i].GroupThrough > 0 {
			src := sources[i]
			readings[i].GroupTraffic = &q.GroupTraffic{Through: groupThrough, Samples: total.samples, Rate: total.rate(), FirstSamples: total.first, FirstMS: total.firstMS(),
				SourceSamples: src.samples, SourceRate: src.rate(), SourceFirstMS: src.firstMS(), AccountFirstMS: src.firstByAccount}
		}
	}
	return readings, rows.Err()
}

// Sum input tokens and elapsed milliseconds, so small accounts cannot skew the group average.
type trafficTotals struct {
	tokens, hits   int64
	ms             float64
	samples, first int
	firstByAccount map[int64]float64
}

func (v *trafficTotals) add(c q.MonitorCache, tokens, hits int64) {
	v.tokens += tokens
	v.hits += hits
	v.samples += c.Samples
	v.ms += c.FirstMS
	v.first += c.FirstSamples
}
func (v trafficTotals) rate() float64 {
	if v.tokens == 0 {
		return 0
	}
	return 100 * float64(v.hits) / float64(v.tokens)
}
func (v trafficTotals) firstMS() float64 { return v.ms / float64(max(1, v.first)) }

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
			_, err = b.exchangeMonitors(ctx, "monitor-traffic", q.TrafficBatch{SameSource: true, Revision: revision, Readings: readings})
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("quality group traffic unavailable", "group", g, "error", err)
		}
	}
}

// History is read separately from live windows. It must never advance a trial or
// block the next traffic collection. Each group gets one shared query per refresh.
type monitorHistory struct {
	refreshAt int64
	sources   map[string]q.CacheHistory
}

func (b *QualityBridge) attachMonitorHistory(ctx context.Context, targets map[string]q.MonitorTarget) {
	now := time.Now().Unix()
	cached := b.watch.history.Load()
	if cached != nil {
		for source, t := range targets {
			if h, ok := cached.sources[source]; ok && now-h.Through < 3600 {
				t.History = h
				targets[source] = t
			}
		}
		if now < cached.refreshAt {
			return
		}
	}
	if len(targets) == 0 || !b.watch.refreshing.CompareAndSwap(false, true) {
		return
	}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer b.watch.refreshing.Store(false)
		end := now / 60 * 60
		groups := map[int64][]q.TrafficRequest{}
		for source, t := range targets {
			if !t.Plan.HasCachePolicy() {
				continue
			}
			groups[t.Group] = append(groups[t.Group], q.TrafficRequest{Source: source, From: end, Through: end, Step: 60, WindowFrom: end - 86400, WindowThrough: end})
		}
		next := monitorHistory{refreshAt: now + 1800, sources: map[string]q.CacheHistory{}}
		for group, requests := range groups {
			if ctx.Err() != nil {
				return
			}
			readings, err := b.readTraffic(ctx, group, requests, targets)
			if err != nil {
				slog.Warn("quality cache history unavailable", "group", group, "error", err)
				for _, r := range requests {
					next.sources[r.Source] = targets[r.Source].History
				}
				continue
			}
			for _, r := range readings {
				next.sources[r.Source] = q.CacheHistory{Through: end, Samples: r.Window.Samples, Rate: r.Window.Rate}
			}
		}
		b.watch.history.Store(&next)
	}()
}
