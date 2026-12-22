package service

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQualityDiagnosisComparison(t *testing.T) {
	in := DiagnosisRequest{Group: 1, Minutes: 30, Cache: 70, First: 5, Error: 5}
	for _, target := range []string{"account", "user", "model", "single"} {
		t.Run(target, func(t *testing.T) {
			var rows []diagnosisSample
			for _, account := range []int64{11, 12} {
				for _, user := range []int64{2, 3} {
					s := diagnosisSample{account: account, user: user, model: "m", endpoint: "chat", stream: true, length: 2, warm: true, result: "ok", count: 10, timed: 10, elapsed: 10000, tokens: 100000, hit: 90000}
					if target == "single" && (account != 11 || user != 2) {
						continue
					}
					if target == "user" && user == 2 || target != "user" && account == 11 {
						s.hit = 10000
						s.elapsed = 110000
						if target == "model" {
							s.model = "other"
						}
						failed := diagnosisSample{account: account, user: user, model: s.model, endpoint: s.endpoint, stream: true, count: 5, result: "provider"}
						if target == "user" {
							failed.result = "client"
						}
						rows = append(rows, failed)
					}
					rows = append(rows, s)
				}
			}
			d := diagnose(in, 123, rows)
			for _, m := range []DiagnosisMetric{d.Cache, d.First, d.Error} {
				require.True(t, m.Breach)
				switch target {
				case "account":
					require.Contains(t, m.Conclusion, "账号 #11")
					require.Equal(t, 2, m.Accounts[0].Worse)
					require.Zero(t, suspectID(m.Users))
				case "user":
					require.Contains(t, m.Conclusion, "用户 #2")
					require.Zero(t, suspectID(m.Accounts))
				default:
					require.NotContains(t, m.Conclusion, "#")
				}
			}
			if target == "account" {
				require.InDelta(t, 50., *d.Cache.Value, .01)
				require.InDelta(t, 90., *d.Cache.Accounts[0].Without, .01)
				require.InDelta(t, 1., *d.First.Accounts[0].Without, .01)
				require.Zero(t, *d.Error.Accounts[0].Without)
			}
		})
	}
}
func TestQualityDiagnosisLimits(t *testing.T) {
	in := DiagnosisRequest{Cache: 70, First: 5, Error: 5}
	d := diagnose(in, 1, nil)
	require.Nil(t, d.Cache.Value)
	require.Nil(t, d.First.Value)
	require.Nil(t, d.Error.Value)
	samples := []diagnosisSample{
		{result: "ok", tokens: 900, hit: 700, timed: 5, elapsed: 5000, warm: true, count: 5},
		{result: "ok", tokens: 100, hit: 0, timed: 5, elapsed: 45000, count: 14},
		{result: "unknown", count: 1}, {result: "cancel", count: 30},
	}
	d = diagnose(in, 1, samples)
	for _, m := range []DiagnosisMetric{d.Cache, d.First, d.Error} {
		require.False(t, m.Breach)
	}
	in.First = 4
	in.Cache = 75
	d = diagnose(in, 1, append(samples, diagnosisSample{result: "platform", count: 4}))
	require.Contains(t, d.First.Conclusion, "未命中")
	require.Contains(t, d.Error.Conclusion, "平台")
	require.Equal(t, int64(24), d.Error.Samples)
	require.Equal(t, int64(30), d.Canceled)
	require.InDelta(t, 70., *d.Cache.Value, .001)
	require.Contains(t, diagnose(in, 1, samples[1:]).Error.Conclusion, "较少")
	require.Contains(t, diagnose(in, 1, []diagnosisSample{{result: "provider", count: 2}}).Error.Conclusion, "样本不足")
}

func TestQualityDiagnosisPostgres(t *testing.T) {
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
  id serial, user_id bigint DEFAULT 2, api_key_id bigint DEFAULT 2, client_request_id text, status_code int, upstream_errors jsonb, account_id bigint,
  created_at timestamptz DEFAULT now()-interval '2 minutes', stream boolean DEFAULT true, inbound_endpoint text DEFAULT '/v1/responses',
  model text DEFAULT 'm', group_id bigint DEFAULT 1, error_owner text, error_phase text, error_type text,
  upstream_status_code int, is_business_limited boolean
);
CREATE TEMP TABLE usage_logs (
  id serial, user_id bigint DEFAULT 2, request_id text, api_key_id bigint DEFAULT 2, account_id bigint DEFAULT 1, group_id bigint DEFAULT 1,
  created_at timestamptz DEFAULT now()-interval '2 minutes', stream boolean DEFAULT true, model text DEFAULT 'm',
  inbound_endpoint text DEFAULT '/v1/responses', first_token_ms int DEFAULT 10, output_tokens int DEFAULT 20,
  input_tokens int, cache_read_tokens int, cache_creation_tokens int DEFAULT 0, duration_ms int DEFAULT 100,
  session_id text, reasoning_effort text, image_count int, video_count int
);

INSERT INTO ops_error_logs (client_request_id,status_code,account_id,error_owner,error_type,upstream_errors) VALUES
 ('retry',200,11,'provider','server_error','[{"failover_result":{"result":"success","final_account_id":12}}]'),
 ('no-usage',200,12,'provider','server_error','[{"failover_result":{"result":"success","final_account_id":12}}]'),
 ('canceled',499,12,'provider','server_error',NULL),
 ('failure',502,12,'provider','server_error',NULL),
 ('failure',502,12,'provider','server_error',NULL),
 ('invalid',400,NULL,'client','invalid_request_error',NULL),
 ('route',503,NULL,'platform','server_error',NULL),
 ('other',400,11,'','',NULL);
INSERT INTO ops_error_logs (client_request_id,status_code,group_id) VALUES ('unrelated',500,2);
INSERT INTO usage_logs (account_id,session_id,request_id,input_tokens,cache_read_tokens,first_token_ms,created_at) VALUES
 (11,'s','client:prior',100,0,9000,now()-interval '32 minutes'),
 (11,'s','client:first',100,0,3000,now()-interval '4 minutes'),
 (11,'s','client:retry:account:11',1000,0,50000,now()-interval '3 minutes'),
 (12,'s','client:retry:account:12',100,800,1000,now()-interval '2 minutes');
INSERT INTO usage_logs (account_id,request_id,input_tokens,cache_read_tokens,stream,group_id) VALUES
 (12,'client:canceled',10,0,true,1),(12,'client:failure',20,0,true,1),
 (12,'client:non-stream',1000,0,false,1),(12,'client:non-stream',1000,0,false,1),
 (12,'client:outside',5000,0,true,2);
`)
	require.NoError(t, err)
	b := &QualityBridge{db: db}
	d, err := b.DiagnoseGroup(context.Background(), DiagnosisRequest{Group: 1, Minutes: 30, Cache: 70, First: 5, Error: 5})
	require.NoError(t, err)
	require.Equal(t, int64(4), d.Success)
	require.Equal(t, int64(2), d.Recovered)
	require.Equal(t, int64(1), d.Canceled)
	require.Equal(t, int64(1), d.Provider)
	require.Equal(t, int64(1), d.Client)
	require.Equal(t, int64(1), d.Platform)
	require.Equal(t, int64(1), d.Unknown)
	require.Equal(t, int64(8), d.Error.Samples)
	require.InDelta(t, 50., *d.Error.Value, .001)
	require.Equal(t, int64(2), d.Followups)
	require.Equal(t, int64(1), d.Switched)
	require.Equal(t, int64(1), d.NoSession)
	require.InDelta(t, 80., *d.FollowCache, .001)
	require.InDelta(t, 40., *d.Cache.Value, .001)
	require.InDelta(t, 2., *d.First.Value, .001)
	require.Equal(t, int64(2), d.First.Samples)
}

func TestQualityDiagnosisDistinguishesFirstTurns(t *testing.T) {
	var samples []diagnosisSample
	for _, user := range []int64{2, 3} {
		samples = append(samples,
			diagnosisSample{account: 11, user: user, result: "ok", tokens: 1000, count: 10},
			diagnosisSample{account: 12, user: user, result: "ok", tokens: 1000, hit: 900, count: 10, follow: 10, followTokens: 1000, followHit: 900},
		)
	}
	d := diagnose(DiagnosisRequest{Cache: 70}, 1, samples)
	require.Contains(t, d.Cache.Conclusion, "首轮")
	require.NotContains(t, d.Cache.Conclusion, "#")
	require.Zero(t, d.Cache.Accounts[0].Matched)
}
