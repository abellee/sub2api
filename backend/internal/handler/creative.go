package handler

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type Creative struct {
	ops     *service.OpsService
	r2      *service.R2BucketService
	db      *sql.DB
	keys    *service.APIKeyService
	hub     *MediaHubController
	oauth   *MCPOAuthHandler
	gateway http.Handler
}

func (h *MediaHubController) Creative() *Creative {
	if h == nil {
		return nil
	}
	return h.creative
}
func (x *Creative) SetGateway(g http.Handler, ops *service.OpsService) { x.gateway, x.ops = g, ops }
func (x *Creative) config(ctx context.Context) (creation.Config, error) {
	var cfg creation.Config
	var raw []byte
	var version int64
	err := x.db.QueryRowContext(ctx, `SELECT config,version FROM creative_mcp_config WHERE singleton`).Scan(&raw, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return creation.Initial(), nil
	}
	if err != nil {
		return cfg, err
	}
	cfg.Upload = creation.Initial().Upload
	err = json.Unmarshal(raw, &cfg)
	cfg.Version = version
	return cfg, err
}
func (x *Creative) enabled(ctx context.Context) bool {
	if x == nil || x.hub.relay == nil || len(os.Getenv("CREATIVE_MCP_SECRET")) < 32 {
		return false
	}
	cfg, err := x.config(ctx)
	return err == nil && cfg.Enabled
}
func (x *Creative) adminRead(c *gin.Context) {
	cfg, err := x.config(c.Request.Context())
	if err != nil {
		response.Error(c, 503, "创作配置读取失败")
		return
	}
	base, _ := x.oauth.oauthBaseURL()
	if base != "" {
		base += "/media"
	}
	response.Success(c, gin.H{"config": cfg, "endpoint": base, "ready": base != "" && x.hub.relay != nil && len(os.Getenv("CREATIVE_MCP_SECRET")) >= 32, "bindings": x.hub.bindings.List()})
}
func (x *Creative) schema(group int64, k string) string {
	b, _ := x.hub.bindings.Get(group)
	return creativeSchema(b, k)
}

func creativeSchema(b mediahub.Binding, k string) string {
	if !b.Enabled {
		return ""
	}
	if creation.IsVideo(k) {
		return b.VideoSchemaID
	}
	if b.EstimateKind == "video" {
		return ""
	}
	return b.SchemaID
}
func (x *Creative) groupCheck(groups map[int64]*service.Group) creation.GroupCheck {
	return func(id int64, kind, model string) error {
		b, _ := x.hub.bindings.Get(id)
		return checkCreativeGroup(groups[id], b, kind, model)
	}
}

func checkCreativeGroup(g *service.Group, b mediahub.Binding, kind, model string) error {
	if g == nil {
		return errors.New("不可用，请选择已启用的余额分组")
	}
	if creativeSchema(b, kind) == "" {
		return errors.New("未启用对应的媒体绑定")
	}
	if !g.ModelAllowlist.Allows(model) {
		return fmt.Errorf("未在白名单中开放模型 %s", model)
	}
	switch g.Platform {
	case service.PlatformOpenAI, service.PlatformGrok:
		return nil
	case service.PlatformGemini:
		if !creation.IsVideo(kind) && g.AllowImageGeneration {
			return nil
		}
	}
	return errors.New("不支持该创作操作")
}

func (x *Creative) adminSave(c *gin.Context) {
	var cfg creation.Config
	if c.ShouldBindJSON(&cfg) != nil {
		response.BadRequest(c, "无效的创作配置")
		return
	}
	if err := cfg.Upload.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	for _, profile := range cfg.ImageProfiles {
		if profile != "adobe" && profile != "gpt" {
			response.BadRequest(c, "图片分组规格无效")
			return
		}
	}
	if cfg.Defaults == nil {
		cfg.Defaults = map[string]creation.Defaults{}
	}
	for k, d := range creation.Initial().Defaults {
		if _, ok := cfg.Defaults[k]; !ok {
			cfg.Defaults[k] = d
		}
	}
	if cfg.Rules == nil {
		cfg.Rules = []creation.Rule{}
	}
	if cfg.Enabled {
		groups, err := x.keys.CreativeGroups(c.Request.Context(), nil)
		if err != nil {
			response.Error(c, 503, "读取分组失败")
			return
		}
		if err := cfg.ValidateWithProfiles(x.groupCheck(groups), func(id int64, model string, video bool) creation.Limits {
			return creativeProfile(cfg, groups[id], model, video)
		}); err != nil {
			response.BadRequest(c, err.Error())
			return
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		response.BadRequest(c, "配置格式错误")
		return
	}
	err = x.db.QueryRowContext(c.Request.Context(), `INSERT INTO creative_mcp_config(singleton,config) VALUES(true,$1) ON CONFLICT(singleton) DO UPDATE SET config=excluded.config,version=creative_mcp_config.version+1 WHERE creative_mcp_config.version=$2 RETURNING version`, string(raw), cfg.Version).Scan(&cfg.Version)
	if errors.Is(err, sql.ErrNoRows) {
		response.Error(c, 409, "配置已更新，请刷新后重试")
		return
	}
	if err != nil {
		response.Error(c, 503, "创作配置保存失败")
		return
	}
	response.Success(c, cfg)
}
func (x *Creative) adminPreview(c *gin.Context) {
	var p struct {
		Config creation.Config `json:"config"`
		Kind   string          `json:"kind"`
		Input  creation.Input  `json:"input"`
	}
	if c.ShouldBindJSON(&p) != nil {
		response.BadRequest(c, "预览参数无效")
		return
	}
	r, a, err := p.Config.Match(p.Kind, p.Input)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	groups, err := x.keys.CreativeGroups(c.Request.Context(), nil)
	if err != nil {
		response.Error(c, 503, "读取分组失败")
		return
	}
	order := []int64{}
	skipped := []int64{}
	check := x.groupCheck(groups)
	models := map[int64]string{}
	issues := map[int64]string{}
	for _, id := range r.Groups {
		models[id] = r.ModelFor(id)
		err := check(id, r.Kind, models[id])
		if err == nil {
			in := a
			in.Model = models[id]
			err = creativeProfile(p.Config, groups[id], in.Model, creation.IsVideo(r.Kind)).Check(in)
		}
		if err != nil {
			skipped = append(skipped, id)
			issues[id] = err.Error()
		} else {
			order = append(order, id)
		}
	}
	response.Success(c, gin.H{"rule": r.Name, "input": a, "order": order, "unbound": skipped, "models": models, "issues": issues})
}
func (x *Creative) Resource(_ context.Context) (string, error) {
	r, err := x.oauth.oauthBaseURL()
	return r + "/media", err
}
func (x *Creative) Internal(c *gin.Context) {
	secret := os.Getenv("CREATIVE_MCP_SECRET")
	if len(secret) < 32 || subtle.ConstantTimeCompare([]byte(secret), []byte(c.GetHeader("X-Creative-Service"))) != 1 {
		c.AbortWithStatus(404)
		return
	}
	c.Header("X-Creative-Host", "1")
	c.Next()
	if !c.GetBool("creative_called") && c.Writer.Status() >= 400 && c.Writer.Status() != 401 && c.Param("tool") != "report_error" {
		subject, _ := middleware.GetAuthSubjectFromContext(c)
		enqueueOpsErrorLog(x.ops, creativeOpsEntry(subject.UserID, creation.ErrorReport{Code: "access", Tool: c.Param("tool")}.Safe(), c.Writer.Status(), "MCP 授权、访问权限或频率检查未通过"))
	}
}
func (x *Creative) Call(c *gin.Context, p *service.MCPPrincipal) {
	if p == nil || p.Scope != service.MCPScopeUser || p.ReadOnly {
		c.AbortWithStatus(403)
		return
	}
	c.Set("creative_called", true)
	tool := c.Param("tool")
	if tool == "report_error" {
		x.receiveError(c, p.UserID)
		return
	}
	if tool == "auth" {
		c.Status(204)
		return
	}

	var a creation.Input
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	dec.DisallowUnknownFields()
	decodeErr := dec.Decode(&a)
	trace := &creativeTrace{userID: p.UserID, report: creation.ErrorReport{Tool: tool, Code: "tool_error", Model: a.Model, Operation: a.Operation, Task: a.Task}.Safe()}
	if decodeErr != nil {
		x.toolFailure(c, p.UserID, trace, 400, "工具参数格式无效", nil)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()

	ctx = context.WithValue(ctx, creativeTraceKey{}, trace)
	result, err := x.execute(ctx, p, tool, a)
	if err != nil {
		var issue creativeIssue
		if errors.As(err, &issue) {
			x.toolFailure(c, p.UserID, trace, 400, string(issue), nil)
			return
		}
		x.toolFailure(c, p.UserID, trace, 503, "创作服务暂不可用。已提交的请求请按原操作编号查询，勿重复生成。", err)
		return
	}
	c.JSON(200, result)
}

type creativeIssue string

func (e creativeIssue) Error() string { return string(e) }
func (x *Creative) execute(ctx context.Context, p *service.MCPPrincipal, tool string, a creation.Input) (any, error) {
	switch tool {
	case "media_get_task":
		return x.task(ctx, p, a)
	case "media_list_tasks":
		return x.list(ctx, p, a.Limit)
	}
	var k, hash string
	switch tool {
	case "media_model_capabilities", "media_prepare_upload", "media_list_models", "media_list_groups", "media_list_group_models":
	case "media_generate_image", "media_generate_video":
		var err error
		hash = creativeFingerprint(tool, a)
		if tool == "media_generate_video" {
			if err := a.ResolveFrameRoles(); err != nil {
				return nil, creativeIssue(err.Error())
			}
		}
		k, err = a.Kind(tool)
		if err != nil {
			return nil, creativeIssue(err.Error())
		}
		if prev, e := x.lookup(ctx, p, creation.Input{Operation: a.Operation}); e == nil {
			return repeatCreative(prev, hash)
		} else if !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
	default:
		return nil, creativeIssue("工具不存在")
	}
	cfg, err := x.config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled || x.hub.relay == nil {
		return nil, creativeIssue("创作服务暂未开放")
	}
	if tool == "media_prepare_upload" {
		return x.prepareUpload(ctx, p, cfg.Upload, a.UploadChallenge)
	}
	user := p.Owner
	if user == nil {
		return nil, creativeIssue("授权用户不存在")
	}
	allowed, err := x.keys.CreativeGroups(ctx, user)
	if err != nil {
		return nil, err
	}
	check := x.groupCheck(allowed)
	candidates := func(r creation.Rule) []*service.Group {
		var out []*service.Group
		for i, id := range r.Groups {
			if i > 0 && !r.Failover {
				break
			}
			if a.Model != "" && r.ModelFor(id) != a.Model {
				continue
			}
			if check(id, r.Kind, r.ModelFor(id)) == nil {
				out = append(out, allowed[id])
			}
		}
		return out
	}
	if tool == "media_list_models" {
		models := []gin.H{}
		for _, r := range cfg.Rules {
			d := cfg.Defaults[r.Kind]
			if !r.Enabled || !d.Enabled || len(candidates(r)) == 0 || a.Model != "" && a.Model != r.Model {
				continue
			}
			models = append(models, gin.H{"model": r.Model, "operation": r.Kind, "spec": r.Spec, "default": d.Model == r.Model, "default_spec": d.Spec})
		}
		return gin.H{"models": models}, nil
	}
	prefs, err := x.readPreferences(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	if tool == "media_list_group_models" {
		return x.listGroupModels(cfg, allowed, prefs, a.Group)
	}
	if tool == "media_model_capabilities" {
		return x.capabilities(ctx, cfg, allowed, prefs, a)
	}
	var options []creation.Option
	if prefs.Custom || tool == "media_list_groups" {
		options, err = x.options(ctx, cfg, allowed, p.UserID, tool == "media_list_groups")
		if err != nil {
			return nil, err
		}
	}
	if tool == "media_list_groups" {
		items := []gin.H{}
		if prefs.Custom {
			for _, f := range prefs.Entries {
				o := creation.FindOption(options, f.Type, f.ID)
				if o == nil {
					continue
				}
				backups := []gin.H{}
				for _, id := range f.BackupIDs {
					if b := creation.FindOption(options, f.Type, id); b != nil {
						backups = append(backups, gin.H{"name": b.Name, "model": f.BackupModels[id], "rate": b.Rate})
					}
				}
				items = append(items, gin.H{
					"group": f.Alias, "type": f.Type, "description": f.Description, "default": f.Default,
					"preferred_model": f.PreferredModel, "rate": o.Rate, "capabilities": o.Capabilities, "backups": backups,
				})
			}
		}
		return gin.H{"custom": prefs.Custom, "groups": items}, nil
	}
	if a.Size == "auto" || strings.Contains(a.Size, "x") {
		if a.Ratio != "" {
			return nil, creativeIssue("精确尺寸或 auto 不能同时指定画幅")
		}
		a.Dimensions = a.Size
		if a.Size == "auto" {
			a.Size = ""
		} else {
			if _, _, ok := creation.Dimensions(a.Size); !ok {
				return nil, creativeIssue("尺寸请填写宽x高，例如 1920x1080")
			}
			a.Size = service.NormalizeImageBillingTierOrDefault(a.Dimensions)
		}
	}
	if a.Resolution == "4K" {
		a.Resolution = "4k"
	}
	if a.Format == "jpg" {
		a.Format = "jpeg"
	}
	rule, params, err := cfg.Select(k, a, prefs, options)
	if err != nil {
		return nil, creativeIssue(err.Error())
	}
	gs := candidates(rule)
	if len(gs) == 0 {
		return nil, creativeIssue("该规格暂无可用的余额计费分组")
	}
	return x.generate(ctx, p, user, params, rule, gs, cfg, hash)
}

// A single GPT model ID can refer to either image service. An explicit admin
// choice survives group renames. Existing groups retain their published names.
func creativeProfile(cfg creation.Config, g *service.Group, model string, video bool) creation.Limits {
	choice := cfg.ImageProfiles[g.ID]
	adobe := choice == "adobe" || choice == "" && (strings.Contains(strings.ToLower(g.Name), "adobe") || strings.Contains(g.Name, "AD盖奶"))
	return creation.Profile(model, video, adobe)
}
func (x *Creative) capabilities(ctx context.Context, cfg creation.Config, allowed map[int64]*service.Group, prefs creation.Preferences, a creation.Input) (any, error) {
	opts, err := x.options(ctx, cfg, allowed, 0, false)
	if err != nil {
		return nil, err
	}
	rows := []gin.H{}
	for _, o := range opts {
		g := allowed[o.ID]
		if g == nil {
			continue
		}
		aliases := []string{}
		if prefs.Custom {
			for _, f := range prefs.Entries {
				if f.ID == o.ID && f.Type == o.Type {
					aliases = append(aliases, f.Alias)
				}
			}
		}
		match := a.Group == "" || strings.EqualFold(a.Group, g.Name)
		for _, name := range aliases {
			match = match || strings.EqualFold(a.Group, name)
		}
		if !match {
			continue
		}
		byModel := map[string]map[string][]string{}
		var order []string
		for _, c := range o.Capabilities {
			if a.Model != "" && a.Model != c.Model {
				continue
			}
			if byModel[c.Model] == nil {
				byModel[c.Model] = map[string][]string{}
				order = append(order, c.Model)
			}
			byModel[c.Model][c.Kind] = append(byModel[c.Model][c.Kind], c.Spec)
		}
		for _, model := range order {
			rows = append(rows, gin.H{"group_name": g.Name, "aliases": aliases, "model": model, "operations": byModel[model], "limits": creativeProfile(cfg, g, model, o.Type == creation.Video)})
		}
	}
	return gin.H{"models": rows, "personal_groups_enabled": prefs.Custom, "upload": cfg.Upload, "instructions": "Catalog only. Check media_list_models for platform rules or media_list_groups for enabled personal aliases. Do not select an unrequested paid model or group."}, nil
}
