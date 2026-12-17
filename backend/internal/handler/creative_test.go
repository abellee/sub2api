package handler

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

type creativeKeyRepo struct{ service.APIKeyRepository }

func (creativeKeyRepo) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	g := &service.Group{ID: id, Platform: service.PlatformOpenAI, Status: service.StatusActive}
	return &service.APIKey{ID: id, UserID: 2, GroupID: &g.ID, Group: g, Key: fmt.Sprintf("mcp:media:2:%d", id), Status: service.StatusActive}, nil
}
func TestCreativeSubmit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		balance  float64
		attempts int
		status   string
	}{{"balance", 0, 0, "failed"}, {"unavailable", 10, 2, "processing"}, {"lost_response", 10, 1, "acceptance_unknown"}, {"rejected", 10, 1, "failed"}} {
		t.Run(tc.name, func(t *testing.T) {
			db, m, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
			require.NoError(t, err)
			x := Creative{db: db, keys: service.NewAPIKeyService(creativeKeyRepo{}, nil, nil, nil, nil, nil, &config.Config{}), hub: &MediaHubController{bindings: bindings, relay: &MediaHubRelayHandler{oai: &OpenAIGatewayHandler{}}}}
			p := &service.MCPPrincipal{UserID: 2, GrantID: "grant-2"}
			user := &service.User{ID: 2, Balance: tc.balance}
			a := creation.Input{Prompt: "tree", Model: "paint", Size: "1K", Operation: "op-test-2", Count: 1}
			m.ExpectExec("INSERT INTO creative_mcp_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
			var groups []*service.Group
			for i := 0; i < 2; i++ {
				gid := int64(i + 4)
				groups = append(groups, &service.Group{ID: gid, Platform: service.PlatformOpenAI})
				require.NoError(t, bindings.Put(mediahub.Binding{Enabled: true, GroupID: gid, SchemaID: "image"}))
				if i >= tc.attempts {
					continue
				}
				marker := fmt.Sprintf("mcp:media:2:%d", gid)
				m.ExpectQuery("SELECT id FROM api_keys").WithArgs(marker).WillReturnError(sql.ErrNoRows)
				m.ExpectQuery("INSERT INTO api_keys").WithArgs(2, gid, marker).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(gid))
				m.ExpectExec("UPDATE creative_mcp_jobs SET key_id").WillReturnResult(sqlmock.NewResult(1, 1))
			}
			m.ExpectExec("UPDATE creative_mcp_jobs SET task_id").WithArgs(p.GrantID, a.Operation, sqlmock.AnyArg(), tc.status).WillReturnResult(sqlmock.NewResult(1, 1))
			count := 0
			x.gateway = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count++
				attempt := r.Context().Value(creativeAttemptKey{}).(*creativeAttempt)
				require.Equal(t, creativeID(p.GrantID, a.Operation), r.Header.Get("X-Idempotency-Key"))
				if tc.name == "unavailable" && count == 1 {
					attempt.unavailable = true
					return
				}
				attempt.sent = true
				switch tc.name {
				case "lost_response":
					w.WriteHeader(502)
				case "rejected":
					attempt.rejected = true
					w.WriteHeader(400)
				default:
					w.WriteHeader(202)
					fmt.Fprint(w, `{"id":"mtask_2"}`)
				}
			})
			result, err := x.generate(context.Background(), p, user, a, creation.Rule{Kind: creation.Image}, groups, 1, "hash")
			if tc.status == "failed" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.status, result.(creativeJob).Status)
			}
			require.Equal(t, tc.attempts, count)
			require.NoError(t, m.ExpectationsWereMet())
		})
	}
}
func TestCreativeResume(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	p := &service.MCPPrincipal{UserID: 2, GrantID: "grant-2"}
	a := creation.Input{Operation: "operation-2", Prompt: "tree"}
	tool := "media_generate_image"
	hash := creativeFingerprint(tool, a)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "GET", r.Method)
		require.Contains(t, r.URL.Path, "/relay/tasks/lookup-")
		require.Equal(t, "2", r.Header.Get(mediahub.HeaderUserID))
		fmt.Fprint(w, `{"task_id":"mtask_2"}`)
	}))
	defer s.Close()
	x := Creative{db: db, hub: &MediaHubController{links: mediahub.NewResultLinkStore(db), relay: &MediaHubRelayHandler{client: s.Client(), cfg: MediaHubConfig{MediadBaseURL: s.URL, RelaySecret: "test"}}}}
	expect := func() {
		m.ExpectQuery("SELECT operation_id").WithArgs("grant-2", 2, a.Operation).WillReturnRows(sqlmock.NewRows([]string{"op", "task", "kind", "model", "spec", "status", "created", "hash", "schema", "key", "group", "alias"}).AddRow(a.Operation, "", "image", "paint", "1K", "acceptance_unknown", time.Now(), hash, "paint", 4, 4, "daily"))
	}
	expect()
	j, err := x.execute(context.Background(), p, tool, a)
	require.NoError(t, err)
	require.Equal(t, "acceptance_unknown", j.(creativeJob).Status)
	expect()
	a.Prompt = "changed"
	_, err = x.execute(context.Background(), p, tool, a)
	require.Error(t, err)
	expect()
	persist := func(status string) {
		m.ExpectExec("UPDATE creative_mcp_jobs SET task_id").WithArgs(p.GrantID, a.Operation, "mtask_2", status).WillReturnResult(sqlmock.NewResult(1, 1))
	}
	persist("processing")
	m.ExpectQuery("SELECT id,user_id,task_id").WithArgs(2, "mtask_2").WillReturnRows(sqlmock.NewRows([]string{"id", "user", "task", "file", "model", "url", "type", "size", "hash", "created", "deleted", "reason"}).AddRow("mf2", 2, "mtask_2", "f2", "paint", "https://example.test/file", "image/png", 100, "sha", time.Now(), nil, ""))
	m.ExpectQuery("SELECT actual_cost").WithArgs(2, 4, "media_task_settle:mtask_2").WillReturnRows(sqlmock.NewRows([]string{"cost"}).AddRow(0.23))
	persist("completed")
	result, err := x.task(context.Background(), p, a)
	require.NoError(t, err)
	job := result.(creativeJob)
	require.Equal(t, "completed", job.Status)
	require.Equal(t, 0.23, *job.Actual)
	require.Equal(t, "mf2", job.Outputs[0]["asset_id"])
	require.NoError(t, m.ExpectationsWereMet())
}
func TestCreativePayload(t *testing.T) {
	refs := []creativeRef{{"image/png", "aW1n"}}
	a := creation.Input{Prompt: "tree", Model: "m", Ratio: "16:9", Resolution: "720p", Duration: 5}
	path, b := creativePayload(service.PlatformGrok, creation.Animate, a, refs)
	require.Equal(t, "/v1/videos/generations", path)
	require.Equal(t, "data:image/png;base64,aW1n", gjson.GetBytes(b, "image.url").String())
	require.Equal(t, int64(5), gjson.GetBytes(b, "duration").Int())
	a.Size = "4K"
	a.Count = 1
	path, b = creativePayload(service.PlatformGemini, creation.Edit, a, refs)
	require.Contains(t, path, "async=true")
	require.Equal(t, "4K", gjson.GetBytes(b, "generationConfig.imageConfig.imageSize").String())
	require.Equal(t, "aW1n", gjson.GetBytes(b, "contents.0.parts.1.inlineData.data").String())
	path, b = creativePayload(service.PlatformOpenAI, creation.Edit, a, refs)
	require.Equal(t, "/v1/images/edits/async", path)
	require.Contains(t, gjson.GetBytes(b, "images.0.image_url").String(), "aW1n")
}
