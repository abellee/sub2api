package handler

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Run only against an empty, disposable local database. The fixture has no provider or paid gateway.
func TestCreativePostgresConcurrency(t *testing.T) {
	port := os.Getenv("CREATIVE_TEST_PG_PORT")
	if port == "" {
		t.Skip("set CREATIVE_TEST_PG_PORT for a disposable local database")
	}
	db, err := sql.Open("postgres", fmt.Sprintf("postgres://postgres@127.0.0.1:%s/creative_mcp_test?sslmode=disable&connect_timeout=3", port))
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE users(id bigint PRIMARY KEY); INSERT INTO users VALUES(2);
 CREATE TABLE mcp_oauth_grants(id varchar(43) PRIMARY KEY,user_id bigint,client_name text); INSERT INTO mcp_oauth_grants VALUES('grant-2',2,'demo');
 CREATE TABLE usage_logs(user_id bigint, api_key_id bigint, request_id text, actual_cost numeric);
 CREATE TABLE media_generation_files(user_id bigint, api_key_id bigint, task_id text, file_id text,download_url text, ready boolean, deleted_at timestamptz);
 CREATE TABLE api_keys(id bigserial PRIMARY KEY,user_id bigint,group_id bigint,key varchar(64) UNIQUE,name text); ALTER SEQUENCE api_keys_id_seq RESTART WITH 4`)
	require.NoError(t, err)
	mig, err := os.ReadFile("../../migrations/292_creative_mcp.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO mcp_oauth_grants VALUES('grant-2b',2,'second');
	INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version,created_at)
	SELECT 'grant-2b',2,'old-'||i,'hash','image','old-model','1K',1,now()-i*interval '1 minute' FROM generate_series(1,13) i`)
	require.NoError(t, err)
	mig, err = os.ReadFile("../../migrations/293_creative_mcp_history_limit.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	var retained int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM creative_mcp_jobs WHERE user_id=2").Scan(&retained))
	require.Equal(t, 10, retained)
	_, err = db.Exec("DELETE FROM mcp_oauth_grants WHERE id='grant-2b'")
	require.NoError(t, err)
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	require.NoError(t, bindings.Put(mediahub.Binding{Enabled: true, GroupID: 4, SchemaID: "paint"}))
	var calls atomic.Int32
	x := Creative{db: db, keys: service.NewAPIKeyService(creativeKeyRepo{}, nil, nil, nil, nil, nil, &config.Config{}), hub: &MediaHubController{bindings: bindings, relay: &MediaHubRelayHandler{oai: &OpenAIGatewayHandler{}}}, gateway: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		r.Context().Value(creativeAttemptKey{}).(*creativeAttempt).sent = true
		w.WriteHeader(202)
		fmt.Fprint(w, `{"id":"mtask_2"}`)
	})}
	ctx := context.Background()
	p := &service.MCPPrincipal{GrantID: "grant-2", UserID: 2}
	prefs, err := x.readPreferences(ctx, 2)
	require.NoError(t, err)
	stale := prefs
	prefs.Custom = true
	prefs.Entries = []creation.Favorite{{Alias: "精品", Type: creation.Image, ID: 4, Default: true}}
	require.NoError(t, x.savePreferences(ctx, 2, &prefs))
	require.ErrorIs(t, x.savePreferences(ctx, 2, &stale), sql.ErrNoRows)
	saved, err := x.readPreferences(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, prefs, saved)
	a := creation.Input{Operation: "example-02", Model: "paint", Prompt: "tree", Size: "1K", Count: 1}
	race := func(run func() error) {
		start := make(chan struct{})
		results := make(chan error, 16)
		for range 16 {
			go func() { <-start; results <- run() }()
		}
		close(start)
		for range 16 {
			require.NoError(t, <-results)
		}
	}
	race(func() error { _, err := x.billingKey(ctx, 2, 4); return err })
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM api_keys`).Scan(&n))
	require.Equal(t, 1, n)
	race(func() error {
		_, err := x.generate(ctx, p, &service.User{ID: 2, Balance: 1}, a, creation.Rule{Kind: creation.Image, Model: a.Model, Groups: []int64{3, 4}, BackupModels: map[int64]string{4: "muse"}, Aliases: map[int64]string{4: "精品"}}, []*service.Group{{ID: 4, Platform: service.PlatformOpenAI}}, 1, "hash")
		return err
	})
	require.Equal(t, int32(1), calls.Load())
	j, err := x.lookup(ctx, p, a)
	require.NoError(t, err)
	require.Equal(t, "mtask_2", j.Task)
	require.Equal(t, "muse", j.Model)
	items, err := x.recentCreations(ctx, 2)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "精品", items[0]["alias"])
	require.Equal(t, "muse", items[0]["model"])
	require.Nil(t, items[0]["cost"])
	_, err = db.Exec("INSERT INTO usage_logs VALUES(2,4,'media_task_settle:mtask_2',0)")
	require.NoError(t, err)
	items, err = x.recentCreations(ctx, 2)
	require.NoError(t, err)
	require.Zero(t, *items[0]["cost"].(*float64))
	_, err = x.lookup(ctx, &service.MCPPrincipal{UserID: 2, GrantID: "other"}, a)
	require.ErrorIs(t, err, sql.ErrNoRows)

	_, err = db.Exec("INSERT INTO mcp_oauth_grants VALUES('grant-2b',2,'second')")
	require.NoError(t, err)
	var seq atomic.Int32
	race(func() error {
		i := seq.Add(1)
		grant := []string{"grant-2", "grant-2b"}[i%2]
		_, err := db.Exec(`INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version,created_at)
		VALUES($1,2,$2::text,'test','image',$2::text,'1K',1,'2099-01-01'::timestamptz + $3 * interval '1 second')`, grant, fmt.Sprintf("new-%02d", i), i)
		return err
	})
	require.NoError(t, db.QueryRow("SELECT count(*) FROM creative_mcp_jobs WHERE user_id=2").Scan(&retained))
	require.Equal(t, 10, retained)
	items, err = x.recentCreations(ctx, 2)
	require.NoError(t, err)
	require.Len(t, items, 10)
	require.Equal(t, "new-16", items[0]["model"])
	require.Equal(t, "new-07", items[9]["model"])
	j, err = x.lookup(ctx, p, creation.Input{Task: "mtask_2"})
	require.NoError(t, err)
	require.Empty(t, j.Model)
	j.Status = "completed"
	x.persist(ctx, p, j)
	result, err := x.generate(ctx, p, &service.User{ID: 2, Balance: 1}, a, creation.Rule{Kind: creation.Image}, nil, 1, "hash")
	require.NoError(t, err)
	require.Equal(t, "completed", result.(creativeJob).Status)
	require.Equal(t, int32(1), calls.Load())
	require.NoError(t, db.QueryRow("SELECT count(*) FROM creative_mcp_jobs WHERE user_id=2").Scan(&retained))
	require.Equal(t, 10, retained)
}
