package service

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/stretchr/testify/require"
)

func TestQualityScope(t *testing.T) {
	g := &OpenAIGatewayService{}
	group := int64(2)
	ctx := WithQualityProtocol(context.Background(), "responses")
	req := OpenAIAccountScheduleRequest{GroupID: &group, RequestedModel: "m"}
	p := q.Point{Group: group, Account: 9, Model: "m", Protocol: "responses"}
	snap := qualitySnapshot{p: q.Rank{Point: p, Excluded: true, Until: time.Now().Unix() + 60}}
	g.quality.Store(&snap)
	_, ok := g.qualityRank(ctx, req, 9)
	require.True(t, ok)
	req.RequestedModel = "m2"
	_, ok = g.qualityRank(ctx, req, 9)
	require.False(t, ok)
	req.RequestedModel = "m"
	_, ok = g.qualityRank(WithQualityProtocol(ctx, "chat"), req, 9)
	require.False(t, ok)
	snap[p] = q.Rank{Point: p, Until: 1, Excluded: true}
	_, ok = g.qualityRank(ctx, req, 9)
	require.False(t, ok)
}
func TestQualityPrefersStrongAccount(t *testing.T) {
	s := openAIResetTestScheduler(0)
	group := int64(2)
	req := OpenAIAccountScheduleRequest{GroupID: &group, RequestedModel: "m"}
	ctx := WithQualityProtocol(context.Background(), "responses")
	scores := qualitySnapshot{}
	var accounts []*Account
	for id, score := range map[int64]float64{1: 15, 2: 95} {
		p := q.Point{Group: group, Account: id, Model: "m", Protocol: "responses"}
		scores[p] = q.Rank{Point: p, Score: score, Boost: 4, Until: time.Now().Unix() + 60}
		accounts = append(accounts, &Account{ID: id})
	}
	s.service.quality.Store(&scores)
	rated := openAIPlanScores(s.buildOpenAIAccountLoadPlan(ctx, req, accounts, nil))
	require.Greater(t, rated[2], rated[1])
	base := openAIPlanScores(s.buildOpenAIAccountLoadPlan(context.Background(), req, accounts, nil))
	require.Equal(t, base[2], base[1])
	require.InDelta(t, base[1]-1.4, rated[1], 1e-8)
	require.InDelta(t, base[2]+1.8, rated[2], 1e-8)
	// An old snapshot may still contain an exclusion flag. Even a zero score keeps the account.
	for point, rank := range scores {
		rank.Score = 0
		rank.Excluded = true
		scores[point] = rank
	}
	rated = openAIPlanScores(s.buildOpenAIAccountLoadPlan(ctx, req, accounts, nil))
	require.Len(t, rated, 2)
	require.InDelta(t, base[1]-2, rated[1], 1e-8)
}
func TestQualityAttempts(t *testing.T) {
	stats := map[int64]*q.Live{1: {}, 2: {}, 3: {}}
	get := func(id int64) *q.Live { return stats[id] }
	attempts := []AccountFailoverAttempt{{Result: "failed", AccountID: 1, StatusCode: 502}, {Result: "failed", AccountID: 2, StatusCode: 400}, {Result: "canceled", AccountID: 3, StatusCode: 499}}
	countQualityAttempts(attempts, 499, "client", "request", "", false, get)
	require.Equal(t, 1, stats[1].Failures)
	require.Equal(t, 1, stats[2].Unknown)
	require.Equal(t, 1, stats[3].Client)
	require.Zero(t, stats[3].Failures)
	require.Equal(t, 1, stats[3].Retries)
}

func TestQualityPassiveCancelsRunningProbes(t *testing.T) {
	p := q.Point{Group: 94, Model: "test", Account: 148, Protocol: "responses"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := QualityBridge{probes: map[q.Point]qualityWorker{p: {ctx, cancel}}}
	c := q.Config{Plans: []q.Plan{{Model: p.Model, Group: p.Group, Protocol: p.Protocol, Enabled: true}}}
	b.stopDisabled(c)
	require.NoError(t, ctx.Err())
	c.Plans[0].PassiveOnly = true
	b.stopDisabled(c)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Empty(t, b.probes)
}

func TestQualityPoolCancellation(t *testing.T) {
	p := q.Point{Group: 1, Account: 9, Model: "m", Protocol: "responses"}
	other := p
	other.Group = 2
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	b := QualityBridge{probes: map[q.Point]qualityWorker{p: {ctx, cancel}, other: {ctx2, cancel2}}}
	b.stopMissing(map[q.Point]*Account{other: {ID: 9}})
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.NoError(t, ctx2.Err())
	require.Len(t, b.probes, 1)
}

func TestQualityReusePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
CREATE TEMP TABLE ops_error_logs (
  api_key_id bigint, client_request_id text, status_code int, upstream_errors jsonb, account_id bigint,
  created_at timestamptz, stream boolean DEFAULT true, inbound_endpoint text DEFAULT '/v1/responses',
  model text DEFAULT 'm', group_id bigint DEFAULT 1, error_owner text, error_phase text, error_type text,
  upstream_status_code int, is_business_limited boolean
);
CREATE TEMP TABLE usage_logs (
  id serial, request_id text, api_key_id bigint DEFAULT 2, account_id bigint DEFAULT 1, group_id bigint DEFAULT 1,
  created_at timestamptz DEFAULT to_timestamp(9999), stream boolean DEFAULT true, model text DEFAULT 'm',
  inbound_endpoint text DEFAULT '/v1/responses', first_token_ms int DEFAULT 10, output_tokens int DEFAULT 20,
  input_tokens int, cache_read_tokens int, cache_creation_tokens int DEFAULT 0, duration_ms int DEFAULT 100,
  session_id text, reasoning_effort text, image_count int, video_count int
);
INSERT INTO ops_error_logs (api_key_id,client_request_id,status_code,account_id,created_at)
 VALUES (2,'bad',499,1,to_timestamp(9999));
INSERT INTO usage_logs (session_id,request_id,input_tokens,cache_read_tokens,created_at)
 VALUES ('ok','start',23938,0,to_timestamp(9000)), ('old','start2',200,0,to_timestamp(8000));
INSERT INTO usage_logs (session_id,request_id,input_tokens,cache_read_tokens) VALUES
 ('ok','next',5081,23936), ('ok','shrink',100,0), ('ok','zero',150,0), ('ok','cap',5,200),
 ('old','late',200,0), ('','a',300,0), ('','b',310,0),
 ('blocked','client:bad:account:1',100,0), ('blocked','after',200,0);
INSERT INTO usage_logs (session_id,api_key_id,input_tokens,cache_read_tokens) VALUES ('ok',3,300,0);
INSERT INTO usage_logs (group_id,request_id,input_tokens,cache_read_tokens,duration_ms) VALUES (2,'unrelated',100,1,50000);
UPDATE usage_logs SET first_token_ms=80 WHERE request_id='cap';
UPDATE usage_logs SET first_token_ms=96 WHERE request_id='client:bad:account:1';
`)
	require.NoError(t, err)
	b := QualityBridge{db: db}
	rows, err := b.observe(context.Background(), q.Plan{Group: 1, Model: "m", Protocol: "responses", Tokens: 8192}, 10000, []int64{1})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 9, rows[0].N)
	require.Equal(t, 9, rows[0].DurationN)
	require.Equal(t, 100., rows[0].Duration)
	require.Equal(t, 5, rows[0].Followups)
	require.Equal(t, 3, rows[0].ReuseSamples)
	require.InDelta(t, 199.9916, rows[0].ReuseSum, .0001)
	v := rows[0].Variation
	require.NotNil(t, v)
	require.Equal(t, q.SampleRange{N: 9, Min: 10, Max: 80}, v.First)
	require.Equal(t, q.SampleRange{N: 3, Min: 0, Max: 100}, v.Reuse)
	require.Equal(t, 5, v.Cache.N)
	require.Zero(t, v.Cache.Min)
	require.InDelta(t, 100.*200/205, v.Cache.Max, .0001)
	require.Equal(t, 9, v.Speed.N)
	require.InDelta(t, 19000./90, v.Speed.Min, .0001)
	require.Equal(t, 950., v.Speed.Max)
}
