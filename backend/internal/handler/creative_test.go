package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"io"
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
			rule := creation.Rule{Kind: creation.Image, Model: a.Model, Groups: []int64{4, 5}, Failover: true, BackupModels: map[int64]string{5: "muse-image-2.0"}}
			models := []string{"paint", "muse-image-2.0"}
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
				m.ExpectExec("UPDATE creative_mcp_jobs SET key_id").WithArgs(p.GrantID, a.Operation, gid, gid, "image", "", "", models[i]).WillReturnResult(sqlmock.NewResult(1, 1))
			}
			message := map[string]string{"balance": "余额不足，请充值后再创建新任务", "rejected": "invalid_image: 图片比例无效"}[tc.name]
			m.ExpectExec("UPDATE creative_mcp_jobs SET task_id").WithArgs(p.GrantID, a.Operation, sqlmock.AnyArg(), tc.status, message).WillReturnResult(sqlmock.NewResult(1, 1))
			count := 0
			x.gateway = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, models[count], gjson.GetBytes(raw, "model").String())
				wantSize := "1K"
				if models[count] == "muse-image-2.0" {
					wantSize = "1024x1024"
				}
				require.Equal(t, wantSize, gjson.GetBytes(raw, "size").String())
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
					fmt.Fprintf(w, `{"error":{"message":%q}}`, message)
				default:
					w.WriteHeader(202)
					fmt.Fprint(w, `{"id":"mtask_2"}`)
				}
			})
			result, err := x.generate(context.Background(), p, user, a, rule, groups, creation.Config{Version: 1}, "hash")
			if tc.status == "failed" {
				require.EqualError(t, err, message)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.status, result.(creativeJob).Status)
				require.Equal(t, models[tc.attempts-1], result.(creativeJob).Model)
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
		m.ExpectQuery("SELECT operation_id").WithArgs("grant-2", 2, a.Operation).WillReturnRows(sqlmock.NewRows([]string{"op", "task", "kind", "model", "spec", "status", "created", "hash", "schema", "key", "group", "alias", "error"}).AddRow(a.Operation, "", "image", "paint", "1K", "acceptance_unknown", time.Now(), hash, "paint", 4, 4, "daily", ""))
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
		m.ExpectExec("UPDATE creative_mcp_jobs SET task_id").WithArgs(p.GrantID, a.Operation, "mtask_2", status, "").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	persist("processing")
	m.ExpectQuery("SELECT id,user_id,task_id").WithArgs(2, "mtask_2").WillReturnRows(sqlmock.NewRows([]string{"id", "user", "task", "file", "model", "url", "type", "size", "hash", "created", "deleted", "reason", "upstream_url"}).AddRow("mf2", 2, "mtask_2", "f2", "paint", "https://example.test/file", "image/png", 100, "sha", time.Now(), nil, "", "https://example.test/source"))
	m.ExpectQuery("SELECT actual_cost").WithArgs(2, 4, "media_task_settle:mtask_2").WillReturnRows(sqlmock.NewRows([]string{"cost"}).AddRow(0.23))
	persist("completed")
	result, err := x.task(context.Background(), p, a)
	require.NoError(t, err)
	job := result.(creativeJob)
	require.Equal(t, "completed", job.Status)
	require.Equal(t, 0.23, *job.Actual)
	require.Equal(t, "mf2", job.Outputs[0]["asset_id"])
	require.Equal(t, "https://example.test/file", job.Outputs[0]["download_url"])
	require.NotContains(t, job.Outputs[0], "upstream_url")
	require.NotContains(t, job.Outputs[0], "b64_json")
	require.NoError(t, m.ExpectationsWereMet())
}
func TestCreativeGPTImageSize(t *testing.T) {
	for _, tc := range []struct{ kind, size, ratio, want string }{
		{creation.Image, "1K", "", "1024x1024"},
		{creation.Image, "1K", "16:9", "1792x1008"},
		{creation.Edit, "2K", "3:4", "1536x2048"},
		{creation.Edit, "4K", "9:16", "2160x3840"},
	} {
		a := creation.Input{Model: "gpt-image-2.5-flare", Size: tc.size, Ratio: tc.ratio}
		_, b := creativePayload(service.PlatformOpenAI, tc.kind, a, nil, creation.Profile(a.Model, false, false))
		require.Equal(t, tc.want, gjson.GetBytes(b, "size").String())
		require.False(t, gjson.GetBytes(b, "aspect_ratio").Exists())
	}
	a := creation.Input{Model: "gpt-image-2", Size: "1K", Ratio: "8:1"}
	_, b := creativePayload(service.PlatformOpenAI, creation.Image, a, nil, creation.Profile(a.Model, false, false))
	require.Equal(t, "1024x128", gjson.GetBytes(b, "size").String())
	a.Model = "muse-image-2.0"
	_, b = creativePayload(service.PlatformOpenAI, creation.Image, a, nil, creation.Profile(a.Model, false, false))
	require.Equal(t, "1024x128", gjson.GetBytes(b, "size").String())
	require.Equal(t, "8:1", gjson.GetBytes(b, "aspect_ratio").String())
}

func TestCreativePayload(t *testing.T) {
	const first = "https://example.test/one?signature=A%2BB&part=1"
	const second = "https://example.test/two"
	assets := creativeAssets{"first": {link: first, mime: "image/png", size: 123}, "second": {link: second, mime: "image/jpeg"}}
	require.Equal(t, mediahub.CreativeReference{MIME: "image/png", Size: 123}, assets.referenceMetadata()["ed7eb5ed47d86178d6d647ea8605510c"])
	a := creation.Input{Prompt: "tree", References: []string{"first"}, Model: "grok-imagine-video", Ratio: "16:9", Resolution: "720p", Duration: 5}
	path, b := creativePayload(service.PlatformGrok, creation.Animate, a, assets, creation.Profile(a.Model, true, false))
	require.Equal(t, "/v1/videos/generations", path)
	require.Equal(t, first, gjson.GetBytes(b, "image.url").String())
	require.Equal(t, int64(5), gjson.GetBytes(b, "duration").Int())
	a.References = append(a.References, "second")
	_, b = creativePayload(service.PlatformGrok, creation.Animate, a, assets, creation.Profile(a.Model, true, false))
	require.Equal(t, second, gjson.GetBytes(b, "images.1.image_url").String())
	a.Model = "gemini-3-pro-image"
	a.Size = "4K"
	a.Count = 1
	path, b = creativePayload(service.PlatformGemini, creation.Edit, a, assets, creation.Profile(a.Model, false, false))
	require.Contains(t, path, "async=true")
	require.Equal(t, "4K", gjson.GetBytes(b, "generationConfig.imageConfig.imageSize").String())
	require.NotContains(t, string(b), "inlineData")
	require.Equal(t, first, gjson.GetBytes(b, "contents.0.parts.1.fileData.fileUri").String())
	require.Equal(t, "image/png", gjson.GetBytes(b, "contents.0.parts.1.fileData.mimeType").String())
	require.Equal(t, second, gjson.GetBytes(b, "contents.0.parts.2.fileData.fileUri").String())
	require.Equal(t, "image/jpeg", gjson.GetBytes(b, "contents.0.parts.2.fileData.mimeType").String())
	for _, model := range []string{"gpt-image-2.5-flare", "grok-imagine-image", "muse-image-2.0"} {
		a.Model = model
		path, b = creativePayload(service.PlatformOpenAI, creation.Edit, a, assets, creation.Profile(model, false, false))
		require.Equal(t, "/v1/images/edits/async", path)
		require.Equal(t, "url", gjson.GetBytes(b, "response_format").String())
		field := "images.0.image_url"
		if model == "muse-image-2.0" {
			field = "images.0"
		}
		require.Equal(t, first, gjson.GetBytes(b, field).String())
		require.NotContains(t, string(b), "base64")
	}
}

type creativeGroupRepo struct{ service.GroupRepository }

func (creativeGroupRepo) ListActive(context.Context) ([]service.Group, error) {
	return []service.Group{
		{ID: 98, Platform: service.PlatformOpenAI, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"gpt-image-2.5-flare"}}},
		{ID: 183, Platform: service.PlatformOpenAI, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"muse-image-2.0"}}},
	}, nil
}

func TestCreativeBackupAdmin(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	for _, id := range []int64{98, 183} {
		require.NoError(t, bindings.Put(mediahub.Binding{Enabled: true, GroupID: id, SchemaID: "image"}))
	}
	x := Creative{db: db, keys: service.NewAPIKeyService(nil, nil, creativeGroupRepo{}, nil, nil, nil, &config.Config{}), hub: &MediaHubController{bindings: bindings}}
	call := func(fn gin.HandlerFunc, payload any) *httptest.ResponseRecorder {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/", bytes.NewReader(raw))
		fn(c)
		return w
	}
	cfg := creation.Initial()
	cfg.Enabled = true
	for _, k := range []string{creation.Image, creation.Edit} {
		cfg.Defaults[k] = creation.Defaults{Enabled: true, Model: "gpt-image-2.5-flare", Spec: "1K", Count: 1}
		cfg.Rules = append(cfg.Rules, creation.Rule{Kind: k, Name: k, Enabled: true, Selectable: true, Failover: true, Model: cfg.Defaults[k].Model, Spec: "1K", Groups: []int64{98, 183}})
	}
	w := call(x.adminSave, cfg)
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "分组 183 未在白名单中开放模型 gpt-image-2.5-flare")
	for i := range cfg.Rules {
		r := &cfg.Rules[i]
		r.BackupModels = map[int64]string{183: "muse-image-2.0"}
		w = call(x.adminPreview, gin.H{"config": cfg, "kind": r.Kind})
		require.Equal(t, 200, w.Code)
		require.Equal(t, "[98,183]", gjson.Get(w.Body.String(), "data.order").Raw)
		require.Equal(t, "muse-image-2.0", gjson.Get(w.Body.String(), "data.models.183").String())
	}
	m.ExpectQuery("INSERT INTO creative_mcp_config").WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(1))
	w = call(x.adminSave, cfg)
	require.Equal(t, 200, w.Code)
	require.Equal(t, "muse-image-2.0", gjson.Get(w.Body.String(), "data.rules.1.backup_models.183").String())
	require.NoError(t, m.ExpectationsWereMet())
	cfg.Rules[0].BackupModels[183] = "invalid model"
	require.Contains(t, call(x.adminSave, cfg).Body.String(), "模型名称格式无效")
	cfg.Rules[0].Groups = []int64{98, 98}
	require.Contains(t, call(x.adminSave, cfg).Body.String(), "在同一条规则中重复")
}

func TestCreativeAllBoundGroups(t *testing.T) {
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	for _, id := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 10, 11} {
		b := mediahub.Binding{Enabled: id != 4, GroupID: id, SchemaID: "image"}
		if id == 10 {
			b.EstimateKind = "video"
		}
		if id == 2 || id == 3 || id == 10 {
			b.VideoSchemaID = "video"
		}
		require.NoError(t, bindings.Put(b))
	}
	x := Creative{hub: &MediaHubController{bindings: bindings, relay: &MediaHubRelayHandler{}},
		keys: service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, &config.Config{})}
	cfg := creation.Initial()
	cfg.Defaults[creation.Image] = creation.Defaults{Enabled: true, Model: "gpt-image-2", Spec: "1K", Count: 1}
	cfg.Defaults[creation.Video] = creation.Defaults{Enabled: true, Model: "grok-imagine-video", Spec: "720p", Duration: 5}
	cfg.Rules = []creation.Rule{
		{Enabled: true, Kind: creation.Image, Model: "gpt-image-2", Spec: "2K", Groups: []int64{1}},
		{Enabled: true, Kind: creation.Image, Model: "paint", Spec: "1K", Groups: []int64{8}},
	}
	group := func(id int64, models ...string) *service.Group {
		return &service.Group{ID: id, Name: fmt.Sprint(id), Platform: service.PlatformOpenAI, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: models}}
	}
	groups := map[int64]*service.Group{
		1:  group(1, "gpt-image-2", "gpt-5"),
		2:  group(2, "grok-imagine-video", "grok-imagine-image"),
		3:  group(3, "grok-imagine-video-1.5"),
		4:  group(4, "gpt-image-2"),
		5:  group(5, "muse-image-2.0", "gpt-image-2.5-flare", "grok-imagine-video"),
		6:  group(6, "gpt-5"),
		7:  group(7, "gpt-image-*"),
		8:  group(8, "paint"),
		9:  group(9, "gpt-image-2"),
		10: group(10, "happywan-720p", "h3-movie-fast-768p", "wan3-t", "omni-1.2-flash", "magi-2"),
		11: group(11, "gemini-nano-banana-3"),
	}
	groups[11].Platform, groups[11].AllowImageGeneration = service.PlatformGemini, true
	price := 0.065
	groups[11].ImagePrice4K = &price
	banana, err := x.capabilities(context.Background(), cfg, groups, creation.Preferences{}, creation.Input{Model: creation.NanoBanana3})
	require.NoError(t, err)
	bananaRows := banana.(gin.H)["models"].([]gin.H)
	require.Len(t, bananaRows, 1)
	require.Contains(t, bananaRows[0]["operations"].(map[string][]string)[creation.Image], "8K")
	require.Contains(t, bananaRows[0]["limits"].(creation.Limits).Specs, "8K")
	result, err := x.capabilities(context.Background(), cfg, groups, creation.Preferences{Custom: true, Entries: []creation.Favorite{{ID: 10, Type: creation.Video, Alias: "电影"}}}, creation.Input{Model: "h3-movie-fast-768p", Group: "电影"})
	require.NoError(t, err)
	rows := result.(gin.H)["models"].([]gin.H)
	require.Len(t, rows, 1)
	require.Equal(t, []string{"768p"}, rows[0]["operations"].(map[string][]string)[creation.Video])
	require.Equal(t, 9, rows[0]["limits"].(creation.Limits).Images)
	groups[2].Platform = service.PlatformGrok
	groups[5].ModelPricing = []service.ChannelModelPricing{{BillingMode: service.BillingModeImage, Models: []string{"not-allowed"}}}
	for _, prices := range []bool{true, false} {
		opts, err := x.options(context.Background(), cfg, groups, 2, prices)
		require.NoError(t, err)
		got := map[string]map[string]bool{}
		for _, o := range opts {
			key := fmt.Sprint(o.ID, o.Type)
			got[key] = map[string]bool{}
			for _, cap := range o.Capabilities {
				require.Equal(t, o.Type, cap.Kind)
				require.NotContains(t, cap.Model, "*")
				got[key][cap.Model] = true
			}
		}
		if prices {
			require.Contains(t, creation.FindOption(opts, creation.Image, 11).Capabilities, creation.Capability{Kind: creation.Image, Model: creation.NanoBanana3, Spec: "8K", Price: &price})
		}
		require.Len(t, got, 9)
		require.Equal(t, map[string]bool{"happywan-720p": true, "h3-movie-fast-768p": true, "wan3-t": true, "omni-1.2-flash": true, "magi-2": true}, got["10video"])
		require.True(t, got["11image"]["gemini-nano-banana-3"])
		require.Equal(t, "2K", creation.FindOption(opts, creation.Image, 1).Capabilities[0].Spec)
		require.Equal(t, map[string]bool{"paint": true}, got["8image"])
		require.Equal(t, map[string]bool{"gpt-image-2": true}, got["1image"])
		require.Equal(t, map[string]bool{"grok-imagine-image": true}, got["2image"])
		require.True(t, got["2video"]["grok-imagine-video"])
		require.True(t, got["3video"]["grok-imagine-video-1.5"])
		require.Equal(t, map[string]bool{"muse-image-2.0": true, "gpt-image-2.5-flare": true}, got["5image"])
		require.True(t, got["7image"]["gpt-image-2"])
	}
}

func TestCreativeDisabledUploadGuidance(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	x := Creative{db: db, hub: &MediaHubController{relay: &MediaHubRelayHandler{}}}
	p := &service.MCPPrincipal{UserID: 2, GrantID: "grant-2", Scope: service.MCPScopeUser}
	for _, tool := range []string{"media_prepare_upload"} {
		m.ExpectQuery("SELECT config,version FROM creative_mcp_config").WillReturnRows(sqlmock.NewRows([]string{"config", "version"}).AddRow(`{"enabled":true,"upload":{"enabled":false}}`, 1))
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/", bytes.NewBufferString("{}"))
		c.Params = gin.Params{{Key: "tool", Value: tool}}
		x.Call(c, p)
		require.GreaterOrEqual(t, w.Code, 400)
		msg := gjson.Get(w.Body.String(), "error").String()
		for _, term := range []string{"暂时无法上传你的图片或文件", "自行上传", "无需登录", "HTTPS", "浏览器", "打开", "发给我"} {
			require.Contains(t, msg, term)
		}
		require.NotContains(t, w.Body.String(), "upload_token")
	}
	require.NoError(t, m.ExpectationsWereMet())
}

type creativeAllowlistRepo struct{ service.GroupRepository }

func (creativeAllowlistRepo) ListActive(context.Context) ([]service.Group, error) {
	groups := []service.Group{}
	for id, name := range []string{"Daily", "Backup", "Hidden", "Unbound", "Disabled", "Open", "Video"} {
		groups = append(groups, service.Group{ID: int64(id + 1), Name: name, Platform: service.PlatformOpenAI, IsExclusive: name == "Hidden", ModelAllowlist: service.GroupModelAllowlist{Enabled: name != "Open", Models: []string{name + "-v2", "custom-*-1", "other"}}})
	}
	return groups, nil
}

func TestCreativeListGroupModels(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	for _, id := range []int64{1, 2, 3, 5, 6, 7} {
		b := mediahub.Binding{GroupID: id, Enabled: id != 5, SchemaID: "image"}
		if id == 7 {
			b.VideoSchemaID = "video"
			b.EstimateKind = "video"
		}
		require.NoError(t, bindings.Put(b))
	}
	x := Creative{db: db, keys: service.NewAPIKeyService(nil, nil, creativeAllowlistRepo{}, nil, nil, nil, &config.Config{}), hub: &MediaHubController{bindings: bindings, relay: &MediaHubRelayHandler{}}}
	p := &service.MCPPrincipal{UserID: 2, Owner: &service.User{ID: 2}, Scope: service.MCPScopeUser, GrantID: "grant-2"}
	call := func(name string, custom bool) *httptest.ResponseRecorder {
		m.ExpectQuery("SELECT config,version FROM creative_mcp_config").WillReturnRows(sqlmock.NewRows([]string{"config", "version"}).AddRow(`{"enabled":true,"defaults":{"image":{"enabled":true,"model":"default-image"}}}`, 1))
		prefs := fmt.Sprintf(`{"custom":%t,"entries":[{"type":"image","id":1,"alias":"主力","backup_ids":[2]},{"type":"image","id":3,"alias":"撤销"}]}`, custom)
		m.ExpectQuery("SELECT preferences,version").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"preferences", "version"}).AddRow(prefs, 1))
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		raw, err := json.Marshal(creation.Input{Group: name})
		require.NoError(t, err)
		c.Request = httptest.NewRequest("POST", "/", bytes.NewReader(raw))
		c.Params = gin.Params{{Key: "tool", Value: "media_list_group_models"}}
		x.Call(c, p)
		return w
	}
	for _, name := range []string{"主力", "daily"} {
		w := call(name, true)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.JSONEq(t, `{"groups":[{"group":"Daily","aliases":["主力"],"allowlist_enabled":true,"models":["Daily-v2","custom-*-1","other"]}]}`, w.Body.String())
	}
	w := call("", false)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.JSONEq(t, `{"groups":[{"group":"Daily","allowlist_enabled":true,"models":["Daily-v2","custom-*-1","other"]},{"group":"Backup","allowlist_enabled":true,"models":["Backup-v2","custom-*-1","other"]},{"group":"Open","allowlist_enabled":false,"models":[]}]}`, w.Body.String())
	for _, name := range []string{"撤销", "Hidden", "Disabled", "Unbound", "Video", "Missing", "主力"} {
		w := call(name, name != "主力")
		require.Equal(t, 400, w.Code, name)
		require.Contains(t, w.Body.String(), "未找到可用的创作分组")
		require.NotContains(t, w.Body.String(), "models")
	}
	require.NoError(t, m.ExpectationsWereMet())
}
