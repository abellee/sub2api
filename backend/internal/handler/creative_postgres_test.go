package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"

	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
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
 CREATE TABLE media_generation_files(user_id bigint, api_key_id bigint, task_id text, file_id text,download_url text, ready boolean, deleted_at timestamptz,content_type text);
 CREATE TABLE ops_error_logs(request_id text,user_id bigint,api_key_id bigint,error_source text,error_phase text,error_body text);
 CREATE TABLE api_keys(id bigserial PRIMARY KEY,user_id bigint,group_id bigint,key varchar(64) UNIQUE,name text); ALTER SEQUENCE api_keys_id_seq RESTART WITH 4`)
	require.NoError(t, err)
	mig, err := os.ReadFile("../../migrations/292_creative_mcp.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO mcp_oauth_grants VALUES('grant-2b',2,'second');
	INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version,created_at)
	SELECT 'grant-2b',2,'old-'||i,'hash','image','old-model','1K',1,'2026-12-19 00:12:00+08'::timestamptz-i*interval '1 minute' FROM generate_series(1,13) i`)
	require.NoError(t, err)
	mig, err = os.ReadFile("../../migrations/293_creative_mcp_history_limit.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	mig, err = os.ReadFile("../../migrations/298_creative_mcp_error_message.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	mig, err = os.ReadFile("../../migrations/301_creative_mcp_receipt_kind.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	mig, err = os.ReadFile("../../migrations/302_creative_mcp_daily_indexes_notx.sql")
	require.NoError(t, err)
	for _, stmt := range strings.Split(strings.TrimSpace(string(mig)), ";") {
		if strings.TrimSpace(stmt) != "" {
			_, err = db.Exec(stmt)
			require.NoError(t, err)
		}
	}
	var retained int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM creative_mcp_jobs WHERE user_id=2").Scan(&retained))
	require.Equal(t, 10, retained)
	t.Run("daily stats", func(t *testing.T) { testCreativeDailyStats(t, db) })
	t.Run("terminal callbacks", func(t *testing.T) { testCreativeTerminalJobs(t, db) })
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
	t.Run("reference uploads", func(t *testing.T) { testCreativeUpload(t, db) })
	prefs, err := x.readPreferences(ctx, 2)
	require.NoError(t, err)
	stale := prefs
	prefs.Custom = true
	prefs.Entries = []creation.Favorite{{Alias: "精品", Type: creation.Image, ID: 4, Default: true, PreferredModel: "paint"}}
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
		_, err := x.generate(ctx, p, &service.User{ID: 2, Balance: 1}, a, creation.Rule{Kind: creation.Image, Model: a.Model, Groups: []int64{3, 4}, BackupModels: map[int64]string{4: "muse"}, Aliases: map[int64]string{4: "精品"}}, []*service.Group{{ID: 4, Platform: service.PlatformOpenAI}}, creation.Config{Version: 1}, "hash")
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
	failed := creativeJob{Operation: "failed-2", Task: "mtask_failed_2", Status: "failed", Error: "invalid_image: 图片比例无效"}
	_, err = db.Exec(`INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version) VALUES('grant-2',2,$1,'hash','image','paint','1K',1)`, failed.Operation)
	require.NoError(t, err)
	x.persist(ctx, p, failed)
	savedFailure, err := x.task(ctx, p, creation.Input{Task: failed.Task})
	require.NoError(t, err)
	require.Equal(t, failed.Error, savedFailure.(creativeJob).Error)
	history, err := x.list(ctx, p, 10)
	require.NoError(t, err)
	require.Equal(t, failed.Error, history.(gin.H)["items"].([]creativeJob)[0].Error)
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
	receipt, err := x.lookup(ctx, p, creation.Input{Task: failed.Task})
	require.NoError(t, err)
	require.Empty(t, receipt.Error)
	j, err = x.lookup(ctx, p, creation.Input{Task: "mtask_2"})
	require.NoError(t, err)
	require.Empty(t, j.Model)
	j.Status = "completed"
	x.persist(ctx, p, j)
	result, err := x.generate(ctx, p, &service.User{ID: 2, Balance: 1}, a, creation.Rule{Kind: creation.Image}, nil, creation.Config{Version: 1}, "hash")
	require.NoError(t, err)
	require.Equal(t, "completed", result.(creativeJob).Status)
	require.Equal(t, int32(1), calls.Load())
	require.NoError(t, db.QueryRow("SELECT count(*) FROM creative_mcp_jobs WHERE user_id=2").Scan(&retained))
	require.Equal(t, 10, retained)
}

func testCreativeTerminalJobs(t *testing.T, db *sql.DB) {
	ctx := context.Background()
	x := &Creative{db: db}
	p := &service.MCPPrincipal{GrantID: "grant-2b", UserID: 2}
	_, err := db.Exec(`INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version,key_id,group_id,schema_id,task_id,status)
		SELECT 'grant-2b',2,id,'hash','image','paint','1K',1,4,4,'paint',id,'acceptance_unknown'
		FROM (VALUES ('mtask_refused'),('mtask_unknown')) AS v(id);
		UPDATE creative_mcp_receipts SET status='acceptance_unknown',key_id=4,task_id=operation_id,group_id=4,schema_id='paint'
		WHERE operation_id IN ('old-12','old-13');
		INSERT INTO ops_error_logs VALUES
		('mtask_refused',2,4,'mcp','upstream','{"code":"media_failed"}'),
		('mtask_unknown',2,5,'mcp','upstream','{"code":"media_failed"}'),
		('old-12',2,4,'mcp','upstream','{"code":"media_failed"}'),
		('mtask_unknown',2,4,'mcp','internal','{"code":"acceptance_unknown"}'),
		('old-13',2,4,'mcp','upstream','{"code":"media_failed"}');
		INSERT INTO media_generation_files VALUES (2,4,'old-13','f0001','url',true,NULL,'image/png')`)
	require.NoError(t, err)
	mig, err := os.ReadFile("../../migrations/318_creative_mcp_terminal_failures.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	check := func(operation, status string) creativeJob {
		t.Helper()
		j, err := x.lookup(ctx, p, creation.Input{Operation: operation})
		require.NoError(t, err)
		require.Equal(t, status, j.Status, operation)
		return j
	}
	check("mtask_refused", "failed")
	check("old-12", "failed")
	check("old-13", "acceptance_unknown")
	check("mtask_unknown", "acceptance_unknown")

	req := mediahub.SettleRequest{UserID: 2, APIKeyID: 4, GroupID: 4, TaskID: "mtask_unknown", CreativeOperation: "mtask_unknown", Status: "failed"}
	failure := &service.OpsInsertErrorLogInput{ErrorMessage: "生成失败"}
	require.NoError(t, x.finishJob(ctx, req, failure))
	require.Equal(t, failure.ErrorMessage, check(req.CreativeOperation, "failed").Error)
	history, err := x.recentCreations(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, "failed", history[0]["status"])
	require.Equal(t, "failed", history[1]["status"])
	req.Status, req.Manual = "succeeded", true
	require.NoError(t, x.finishJob(ctx, req, nil))
	require.Empty(t, check(req.CreativeOperation, "completed").Error)
	req.Status, req.Manual = "failed", false
	require.NoError(t, x.finishJob(ctx, req, failure))
	check(req.CreativeOperation, "completed")
	req.CreativeOperation, req.TaskID = "old-13", "old-13"
	req.Status = "succeeded"
	require.NoError(t, x.finishJob(ctx, req, nil))
	check("old-13", "completed")

	// The callback wins the race against the 202, even with the same operation
	// under two grants. The late response must not undo it.
	_, err = db.Exec(`INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version,key_id,group_id,schema_id)
		SELECT id,2,'fast-02','hash','image','paint','1K',1,4,4,'paint' FROM mcp_oauth_grants`)
	require.NoError(t, err)
	req.CreativeOperation, req.TaskID, req.Status = "fast-02", "mtask_fast", "failed"
	req.CreativeLookup = creativeLookupKey(2, 4, 4, "paint", p.GrantID, req.CreativeOperation)
	require.NoError(t, x.finishJob(ctx, req, failure))
	x.persist(ctx, p, creativeJob{Operation: req.CreativeOperation, Task: req.TaskID, Status: "processing"})
	require.Equal(t, req.TaskID, check("fast-02", "failed").Task)
	p.GrantID = "grant-2"
	require.Empty(t, check("fast-02", "submitting").Task)
	_, err = db.Exec("DELETE FROM creative_mcp_jobs WHERE operation_id='fast-02'")
	require.NoError(t, err)
}

func testCreativeDailyStats(t *testing.T, db *sql.DB) {
	// old-13 is just before midnight, old-12 and old-11 are legacy receipts without kind.
	_, err := db.Exec(`UPDATE creative_mcp_receipts SET status='failed' WHERE operation_id='old-12';
    UPDATE creative_mcp_receipts SET status='expired',task_id='mtask_old',key_id=4 WHERE operation_id='old-11';
    INSERT INTO media_generation_files VALUES
      (2,4,'mtask_old','f0001','url',true,now(),'image/png'),
      (2,4,'mtask_old','f0002','url',true,now(),'image/png'),
      (2,4,'mtask_pending','f0001','url',false,NULL,'video/mp4');
    INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version,created_at,key_id,task_id,status)
    SELECT 'grant-2b',2,task,'hash',kind,'model','spec',1,created::timestamptz,4,task,status FROM (VALUES
      ('mtask_edit','edit','completed','2026-12-19 12:00+08'),
      ('mtask_video','video','processing','2026-12-19 13:00+08'),
      ('mtask_pending','animate','settling','2026-12-19 14:00+08'),
      ('mtask_failed','image','failed','2026-12-19 23:59:59+08'),
      ('mtask_next','image','completed','2026-12-20 00:00+08')
    ) AS v(task,kind,status,created);
    INSERT INTO ops_error_logs VALUES
      ('mtask_video',2,4,'mcp','upstream'),('mtask_video',2,4,'mcp','upstream'),
      ('mtask_pending',2,4,'mcp','internal'),('mtask_pending',2,5,'mcp','upstream')`)
	require.NoError(t, err)
	x := Creative{db: db}
	start := time.Date(2026, 12, 19, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	stats, err := x.dailyStats(context.Background(), start)
	require.NoError(t, err)
	require.Equal(t, creativeDailyStats{Date: "2026-12-19", Timezone: "Asia/Shanghai", Total: 16, Succeeded: 2, Failed: 3, Pending: 11, Images: 13, Videos: 2, Unclassified: 1}, stats)
	empty, err := x.dailyStats(context.Background(), start.AddDate(0, 0, 2))
	require.NoError(t, err)
	require.Equal(t, creativeDailyStats{Date: "2026-12-21", Timezone: "Asia/Shanghai"}, empty)
}

type creativeGrantFixture struct {
	service.MCPOAuthRepository
	service.UserRepository
	grant service.MCPOAuthGrant
}

func (f *creativeGrantFixture) GetGrant(_ context.Context, id string) (*service.MCPOAuthGrant, error) {
	if id != f.grant.ID {
		return nil, service.ErrMCPOAuthNotFound
	}
	return &f.grant, nil
}
func (f *creativeGrantFixture) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id, TokenVersionResolved: true, Status: service.StatusActive}, nil
}

type creativeR2Settings struct {
	service.R2AccountRepository
	limit int
}

func (s *creativeR2Settings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{"r2_api_upload": fmt.Sprintf(`{"concurrency":%d}`, s.limit)}, nil
}

func testCreativeUpload(t *testing.T, db *sql.DB) {
	const base = "https://example.test/api/v1/mcp"
	fixture := &creativeGrantFixture{grant: service.MCPOAuthGrant{ID: "grant-2", UserID: 2, Scope: service.MCPScopeUser, Resource: base + "/media", ExpiresAt: time.Now().Add(time.Hour)}}
	oauth := NewMCPOAuthHandler(service.NewMCPOAuthService(fixture, fixture), nil, nil, nil, &config.Config{MCP: config.MCPConfig{PublicURL: base}})
	settings := &creativeR2Settings{limit: 2}
	x := Creative{db: db, oauth: oauth, r2: service.NewR2BucketService(settings, nil, &config.Config{}, db), hub: &MediaHubController{relay: &MediaHubRelayHandler{}}}
	p := &service.MCPPrincipal{Scope: service.MCPScopeUser, UserID: 2, GrantID: "grant-2"}
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO creative_mcp_config(config) VALUES('{"enabled":true,"upload":{"enabled":true,"max_mib":512,"minutes":43200}}')`)
	require.NoError(t, err)
	item, err := x.execute(ctx, p, "media_prepare_upload", creation.Input{})
	require.NoError(t, err)
	require.Equal(t, base+"/reference/client.py", item.(gin.H)["client_url"])
	require.NotContains(t, item, "upload_token")
	require.EqualValues(t, 512<<20, item.(gin.H)["max_bytes"])
	require.Equal(t, 2, item.(gin.H)["max_files"])
	batch := func(values ...string) error {
		_, err := x.execute(ctx, p, "media_prepare_upload", creation.Input{UploadChallenges: values})
		return err
	}
	a, b, c := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	require.ErrorContains(t, batch(a, b, c), "2 个文件")
	require.Error(t, batch(a, "bad"))
	require.Error(t, batch(a, a))
	_, err = x.execute(ctx, p, "media_prepare_upload", creation.Input{UploadChallenge: a, UploadChallenges: []string{b}})
	require.Error(t, err)
	settings.limit = 3
	require.NoError(t, batch(a, b, c))
	fresh := strings.Repeat("d", 64)
	require.Error(t, batch(fresh, a))
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM creative_mcp_uploads").Scan(&count))
	require.Equal(t, 3, count)
	proof := strings.Repeat("b", 64)
	challenge := fmt.Sprintf("%x", sha256.Sum256([]byte(proof)))
	approve := func() error {
		_, err := x.execute(ctx, p, "media_prepare_upload", creation.Input{UploadChallenge: challenge})
		return err
	}
	require.NoError(t, approve())
	require.Error(t, approve())
	request := func(action, token string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"size":536870913}`))
		c.Request.Header.Set("X-Upload-Token", token)
		c.Params = gin.Params{{Key: "action", Value: action}}
		x.UploadReference(c)
		return c.Writer.Status()
	}
	require.Equal(t, 202, request("begin", challenge))
	require.Equal(t, 202, request("ready", challenge))
	require.Equal(t, 204, request("ready", proof))
	require.Equal(t, 400, request("begin", proof))
	now := time.Now()
	fixture.grant.RevokedAt = &now
	require.Equal(t, 403, request("begin", proof))
	fixture.grant.RevokedAt = nil
	for _, file := range []string{"295_r2_direct_uploads.sql", "296_r2_cleanup.sql"} {
		migration, err := os.ReadFile("../../migrations/" + file)
		require.NoError(t, err)
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	// A lost finish response can be recovered with the original proof only.
	id := "r2-" + challenge
	_, err = db.Exec(`DELETE FROM creative_mcp_uploads WHERE id=$1`, id)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO r2_uploads(id,owner_id,account_id,jurisdiction,bucket,object_key,bytes,expires_at,delete_at)
		VALUES($1,'mcp:grant-2','test','default','bucket','key',9,now(),now()+interval '1 hour')`, id)
	require.NoError(t, err)
	require.Equal(t, 202, request("status", proof))
	_, err = db.Exec(`UPDATE r2_uploads SET finished_at=now() WHERE id=$1`, id)
	require.NoError(t, err)
	require.Equal(t, 202, request("status", challenge))
	require.Equal(t, 200, request("status", proof))
	fixture.grant.RevokedAt = &now
	require.Equal(t, 403, request("status", proof))
	fixture.grant.RevokedAt = nil
	_, err = db.Exec(`UPDATE r2_uploads SET delete_at=now() WHERE id=$1`, id)
	require.NoError(t, err)
	require.Equal(t, 202, request("status", proof))
}
