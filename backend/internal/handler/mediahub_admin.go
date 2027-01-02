package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// MediaHubController serves configuration even when generation has not been enabled yet.
type MediaHubController struct {
	callbacks *service.MediaCallbacks
	creative  *Creative
	settings  *mediahub.SettingsStore
	bindings  *mediahub.BindingStore
	relay     *MediaHubRelayHandler
	links     *mediahub.ResultLinkStore
}

func DefaultMediaHubSettings() mediahub.Settings {
	c := LoadMediaHubConfig()
	return mediahub.Settings{Enabled: c.MediadBaseURL != "" && c.RelaySecret != "" && c.CallbackSecret != "", MediadBaseURL: c.MediadBaseURL, ManagementToken: os.Getenv("MEDIAHUB_MANAGEMENT_TOKEN"), RelaySecret: c.RelaySecret, CallbackSecret: c.CallbackSecret, StorePath: c.StorePath, ForwardSeconds: int(c.ForwardTimeout / time.Second), SyncWaitSeconds: mediahub.DefaultSyncWaitSeconds, ManagementSeconds: 30}
}

func NewMediaHubController(path string, defaults mediahub.Settings, oai *OpenAIGatewayHandler, links ...*mediahub.ResultLinkStore) (*MediaHubController, error) {
	store, err := mediahub.OpenSettings(path, defaults)
	if err != nil {
		return nil, err
	}
	s := store.Active()
	bindings, err := mediahub.NewBindingStore(s.StorePath)
	if err != nil {
		return nil, err
	}
	h := &MediaHubController{settings: store, bindings: bindings}
	if len(links) > 0 {
		h.links = links[0]
	}
	if s.Enabled && oai != nil {
		h.relay, err = newMediaHubRelay(oai, MediaHubConfig{MediadBaseURL: s.MediadBaseURL, RelaySecret: s.RelaySecret, CallbackSecret: s.CallbackSecret, StorePath: s.StorePath, ForwardTimeout: time.Duration(s.ForwardSeconds) * time.Second, SyncWait: time.Duration(s.SyncWaitSeconds) * time.Second})
		if err != nil {
			return nil, err
		}
		h.relay.bindings = bindings
		if oai.apiKeyService != nil {
			oai.apiKeyService.SetAggregateMediaBinding(func(id int64) service.AggregateMediaBinding {
				b, _ := bindings.Get(id)
				return service.AggregateMediaBinding{Enabled: b.Enabled, Video: b.VideoSchemaID != "", EstimateKind: b.EstimateKind}
			})
		}
		if len(links) > 0 {
			h.relay.links = links[0]
			h.relay.settle.ArchiveLinks = links[0]
			h.relay.settle.SetFileDeletionSink(links[0])
		}
	}
	return h, nil
}

func InitMediaHub(h *Handlers) error {
	if h.MediaHub != nil {
		return nil
	}
	path := os.Getenv("MEDIAHUB_CONFIG_PATH")
	if path == "" {
		path = filepath.Join("data", "mediahub_settings.json")
	}
	var err error
	h.MediaHub, err = NewMediaHubController(path, DefaultMediaHubSettings(), h.OpenAIGateway, h.MediaLinks)
	if err == nil && h.MediaCallbacks != nil {
		h.MediaHub.callbacks = h.MediaCallbacks
		if h.MediaHub.relay != nil {
			h.MediaHub.relay.settle.Notify = h.MediaHub.notifyUser
		}
	}
	if err == nil && h.MediaHub.relay != nil && h.Admin != nil && h.Admin.R2Buckets != nil && h.Admin.R2Buckets.Service != nil {
		r2 := h.Admin.R2Buckets.Service
		h.MediaHub.relay.settle.VideoArchive = func(ctx context.Context, in mediahub.VideoArchiveRequest) (any, error) {
			return r2.VideoArchive(ctx, in.Action, in.UserID, in.TaskID, in.FileID, in.Size, in.ContentType)
		}
	}
	if err == nil && h.CreativeDB != nil && h.MCPOAuth != nil && h.APIKey != nil {
		x := &Creative{db: h.CreativeDB, hub: h.MediaHub, oauth: h.MCPOAuth, keys: h.APIKey.apiKeyService}
		if h.Admin != nil && h.Admin.R2Buckets != nil {
			x.r2 = h.Admin.R2Buckets.Service
		}
		h.MediaHub.creative = x
		if h.MediaHub.relay != nil {
			h.MediaHub.relay.creative = x
		}
		h.MCPOAuth.creative = x
	}
	if err == nil && h.MediaHub.relay != nil && h.Gateway != nil {
		h.MediaHub.relay.accounts = h.Gateway.gatewayService
	}
	return err
}

func (h *MediaHubController) Relay(c *gin.Context) {
	if h.relay == nil {
		response.Error(c, 503, "图片与视频服务未启用，保存配置后请重启主站")
		return
	}
	h.relay.Relay(c)
}
func (h *MediaHubController) Callback(c *gin.Context) {
	if h.relay == nil {
		response.Error(c, 503, "图片与视频服务未启用")
		return
	}
	h.relay.SettleCallback(c)
}

// RegisterAdmin must only be called on an authenticated administrator group.
func (h *MediaHubController) RegisterAdmin(admin *gin.RouterGroup) {
	g := admin.Group("/media-service")
	g.POST("/tasks/:id/settle", h.settleIssue)
	g.POST("/shouling/:id/:action", h.configureVideoHook)
	if h.creative != nil {
		g.GET("/creative", h.creative.adminRead)
		g.GET("/creative/stats", h.creative.adminStats)
		g.PUT("/creative", h.creative.adminSave)
		g.POST("/creative/preview", h.creative.adminPreview)
	}
	g.GET("/records", func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Query("user_id"), 10, 64)
		if err != nil || id <= 0 {
			response.Error(c, 400, "请输入有效用户 ID")
			return
		}
		records, err := h.links.List(c.Request.Context(), id, "")
		if err != nil {
			response.Error(c, 503, "下载记录数据库不可用")
			return
		}
		type adminRecord struct {
			mediahub.ResultLink
			Source string `json:"upstream_url,omitempty"`
		}
		out := make([]adminRecord, 0, len(records))
		for _, record := range records {
			out = append(out, adminRecord{record, record.UpstreamURL})
		}
		c.Header("Cache-Control", "no-store")
		response.Success(c, gin.H{"records": out})
	})
	g.GET("/config", h.getConfig)
	g.PUT("/config", h.putConfig)
	g.GET("/bindings", func(c *gin.Context) { response.Success(c, gin.H{"bindings": h.bindings.List()}) })
	g.PUT("/bindings/:id", h.putBinding)
	g.DELETE("/bindings/:id", h.deleteBinding)
	g.Any("/agent/*path", h.agent)
}

func (h *MediaHubController) getConfig(c *gin.Context) { response.Success(c, h.settings.View()) }
func (h *MediaHubController) putConfig(c *gin.Context) {
	next := h.settings.Desired()
	if err := c.ShouldBindJSON(&next); err != nil {
		response.Error(c, 400, "配置格式不正确")
		return
	}
	if err := h.settings.Update(next); err != nil {
		response.Error(c, 400, err.Error())
		return
	}
	response.Success(c, h.settings.View())
}

var mediaID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (h *MediaHubController) putBinding(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, 400, "分组 ID 必须是正整数")
		return
	}
	var b mediahub.Binding
	if err = c.ShouldBindJSON(&b); err != nil {
		response.Error(c, 400, "绑定格式不正确")
		return
	}
	b.GroupID = id
	if !mediaID.MatchString(b.SchemaID) || (b.VideoSchemaID != "" && !mediaID.MatchString(b.VideoSchemaID)) || (b.EstimateKind != "image" && b.EstimateKind != "video" && b.EstimateKind != "token") {
		response.Error(c, 400, "请选择有效规则和图片、视频或 Token 估算方式")
		return
	}
	if b.Enabled {
		for _, schema := range []string{b.SchemaID, b.VideoSchemaID} {
			if schema == "" {
				continue
			}
			if _, err = h.client().Request(c.Request.Context(), "GET", "/management/schemas/"+url.PathEscape(schema), nil); err != nil {
				response.Error(c, 400, "启用前请先保存对应规则并确认微服务可用")
				return
			}
		}
	}
	if err = h.bindings.Put(b); err != nil {
		response.Error(c, 503, "绑定保存失败")
		return
	}
	response.Success(c, b)
}
func (h *MediaHubController) deleteBinding(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, 400, "分组 ID 不正确")
		return
	}
	deleted, err := h.bindings.Delete(id)
	if err != nil {
		response.Error(c, 503, "绑定删除失败")
		return
	}
	response.Success(c, gin.H{"deleted": deleted})
}
func (h *MediaHubController) client() *mediahub.ManagementClient {
	return mediaManagementClient(h.settings.Desired())
}
func mediaManagementClient(s mediahub.Settings) *mediahub.ManagementClient {
	return &mediahub.ManagementClient{BaseURL: s.MediadBaseURL, Token: s.ManagementToken, HTTP: &http.Client{Timeout: time.Duration(s.ManagementSeconds) * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func allowedMediaAgent(method, path string) bool {
	switch path {
	case "/capabilities":
		return method == "GET"
	case "/upstream-links":
		return method == "GET"
	case "/upstream-links/whitelist":
		return method == "GET" || method == "PUT"
	case "/config", "/callback":
		return method == "GET" || method == "PUT"
	case "/schemas", "/tasks/pending", "/tasks/issues", "/shouling":
		return method == "GET"
	case "/callback/test", "/dry-run":
		return method == "POST"
	}
	p := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(p) == 2 && p[0] == "schemas" && mediaID.MatchString(p[1]) {
		return method == "GET" || method == "PUT" || method == "DELETE"
	}
	return len(p) == 3 && p[0] == "tasks" && mediaID.MatchString(p[1]) && p[2] == "recover" && method == "POST"
}
func (h *MediaHubController) agent(c *gin.Context) {
	path, method := c.Param("path"), c.Request.Method
	if !allowedMediaAgent(method, path) {
		response.Error(c, 404, "接口不存在")
		return
	}
	if method == "DELETE" && strings.HasPrefix(path, "/schemas/") {
		for _, b := range h.bindings.List() {
			if b.Enabled && (b.SchemaID == strings.TrimPrefix(path, "/schemas/") || b.VideoSchemaID == strings.TrimPrefix(path, "/schemas/")) {
				response.Error(c, 409, "请先停用引用该规则的分组绑定")
				return
			}
		}
	}
	var body any
	if method == "PUT" || method == "POST" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
		var raw json.RawMessage
		if err := c.ShouldBindJSON(&raw); err != nil {
			response.Error(c, 400, "请输入有效 JSON")
			return
		}
		body = raw
		if path == "/callback" {
			var cb mediahub.CallbackConfig
			if json.Unmarshal(raw, &cb) != nil {
				response.Error(c, 400, "通知配置不正确")
				return
			}
			// The main-site key is authoritative, and is never returned to the browser.
			if cb.CallbackSecret != "" {
				response.Error(c, 400, "请在主站连接配置中设置通知密钥")
				return
			}
			cb.CallbackSecret = h.settings.Desired().CallbackSecret
			body = cb
		}
	}
	endpoint := "/management" + path
	if path == "/capabilities" {
		endpoint = path
	}
	if path == "/shouling" {
		endpoint += "?q=" + url.QueryEscape(c.Query("q"))
	}
	if path == "/upstream-links" || path == "/tasks/issues" {
		query := url.Values{}
		keys := []string{"domain", "page", "page_size"}
		if path == "/tasks/issues" {
			keys = []string{"kind", "q", "page", "page_size"}
		}
		for _, key := range keys {
			if value := c.Query(key); value != "" {
				query.Set(key, value)
			}
		}
		if len(query) > 0 {
			endpoint += "?" + query.Encode()
		}
	}
	settings := h.settings.Desired()
	if path == "/tasks/issues" || path == "/shouling" {
		c.Header("Cache-Control", "no-store")
		settings = h.settings.Active()
	}
	out, err := mediaManagementClient(settings).Request(c.Request.Context(), method, endpoint, body)
	if err != nil {
		response.Error(c, 502, fmt.Sprintf("微服务请求失败：%s", safeMediaError(err, settings)))
		return
	}
	response.Success(c, json.RawMessage(out))
}

// Keep the provider connection entirely server-side. The browser only chooses a task and seconds.
func (h *MediaHubController) settleIssue(c *gin.Context) {
	id := c.Param("id")
	var in struct {
		Seconds *int `json:"seconds"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if !mediaID.MatchString(id) || c.ShouldBindJSON(&in) != nil {
		response.Error(c, 400, "任务号或计费秒数不正确")
		return
	}
	if h.relay == nil {
		response.Error(c, 503, "媒体服务未启用")
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	body := gin.H{"admin_id": subject.UserID, "seconds": in.Seconds}
	client := mediaManagementClient(h.settings.Active())
	ctx := c.Request.Context()
	for attempt := 0; attempt < 2; attempt++ {
		raw, err := client.Request(ctx, http.MethodPost, "/management/tasks/"+id+"/settle", body)
		var out struct {
			Outcome   string `json:"outcome"`
			AccountID int64  `json:"account_id"`
		}
		if err != nil || json.Unmarshal(raw, &out) != nil || out.Outcome == "" {
			response.Error(c, 502, "无法确认处理结果，请刷新任务状态")
			return
		}
		if out.Outcome != "connection" {
			response.Success(c, gin.H{"outcome": out.Outcome})
			return
		}
		if out.AccountID <= 0 || attempt != 0 {
			break
		}
		account, err := h.relay.settlementAccount(ctx, out.AccountID, 0, id, "")
		if err != nil {
			break
		}
		base, credential := account.MediaRelayBaseURL(), account.GetCredential("api_key")
		if base == "" || credential == "" {
			break
		}
		body["base"], body["credential"] = base, credential
	}
	response.Success(c, gin.H{"outcome": "connection"})
}

// The browser only chooses an account. Neither the provider key nor signing
// secret is accepted from the browser or returned in management responses.
func (h *MediaHubController) configureVideoHook(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	action := c.Param("action")
	if err != nil || id <= 0 || (action != "enable" && action != "disable" && action != "check") {
		response.Error(c, 400, "账号或操作无效")
		return
	}
	if h.relay == nil {
		response.Error(c, 503, "媒体服务未启用")
		return
	}
	ctx := c.Request.Context()
	account, err := h.relay.settlementAccount(ctx, id, 0, "", "")
	if err != nil || account == nil || strings.TrimRight(account.MediaRelayBaseURL(), "/") != "https://shoulingai.du4s.com" || account.GetCredential("api_key") == "" {
		response.Error(c, 400, "请选择支持视频回调的上游账号")
		return
	}
	data, err := mediaManagementClient(h.settings.Active()).Request(ctx, "POST", "/management/shouling", gin.H{"action": action, "account_id": id, "credential": account.GetCredential("api_key")})
	var result struct {
		Error string `json:"error"`
	}
	if err != nil || json.Unmarshal(data, &result) != nil {
		response.Error(c, 502, "媒体服务未能确认回调配置，请检查启用状态")
		return
	}
	response.Success(c, result)
}

func safeMediaError(err error, s mediahub.Settings) string {
	v := err.Error()
	for _, key := range []string{s.ManagementToken, s.RelaySecret, s.CallbackSecret} {
		if key != "" {
			v = strings.ReplaceAll(v, key, "[已隐藏]")
		}
	}
	return v
}
