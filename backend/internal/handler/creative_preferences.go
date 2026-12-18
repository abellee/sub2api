package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (x *Creative) readPreferences(ctx context.Context, uid int64) (creation.Preferences, error) {
	p := creation.Preferences{Entries: []creation.Favorite{}}
	var raw []byte
	var version int64
	err := x.db.QueryRowContext(ctx, `SELECT preferences,version FROM creative_mcp_preferences WHERE user_id=$1`, uid).Scan(&raw, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(raw, &p)
	p.Version = version
	return p, err
}

func (x *Creative) mediaCatalog(ctx context.Context, groups map[int64]*service.Group) []creation.GroupModels {
	var catalog []creation.GroupModels
	for _, b := range x.hub.bindings.List() {
		g := groups[b.GroupID]
		if !b.Enabled || g == nil {
			continue
		}
		images, videos := x.hub.relay.accounts.CreativeMediaModels(ctx, g, b.EstimateKind == "video")
		if creativeSchema(b, creation.Image) != "" {
			catalog = append(catalog, creation.GroupModels{ID: g.ID, Family: creation.Image, Models: images})
		}
		if creativeSchema(b, creation.Video) != "" {
			catalog = append(catalog, creation.GroupModels{ID: g.ID, Family: creation.Video, Models: videos})
		}
	}
	return catalog
}

func (x *Creative) options(ctx context.Context, cfg creation.Config, groups map[int64]*service.Group, uid int64, prices bool) ([]creation.Option, error) {
	opts := cfg.Options(x.groupCheck(groups), x.mediaCatalog(ctx, groups)...)
	if len(opts) == 0 {
		return []creation.Option{}, nil
	}
	if !prices {
		return opts, nil
	}
	rates, err := x.keys.GetUserGroupRates(ctx, uid)
	if err != nil {
		return nil, err
	}
	for i := range opts {
		o := &opts[i]
		g := groups[o.ID]
		o.Name = g.Name
		o.Rate = g.RateMultiplier
		if rate, ok := rates[o.ID]; ok {
			o.Rate = rate
		}
		if o.Type == creation.Video && g.VideoRateIndependent {
			o.Rate = g.VideoRateMultiplier
		}
		if o.Type == creation.Image && g.ImageRateIndependent {
			o.Rate = g.ImageRateMultiplier
		}
		for j := range o.Capabilities {
			cap := &o.Capabilities[j]
			if o.Type == creation.Video {
				if _, known := service.LookupVideoBillingResolution(cap.Spec); known {
					cap.Price = g.GetVideoPriceForModel(cap.Model, cap.Spec)
				}
			} else {
				cap.Price = g.GetImagePrice(mediaImagePriceTier(cap.Spec))
			}
		}
	}
	return opts, nil
}
func (x *Creative) preferences(c *gin.Context) {
	uid, ok := x.hub.libraryOwner(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	cfg, err := x.config(ctx)
	if err != nil {
		response.Error(c, 503, "创作配置读取失败")
		return
	}
	if !cfg.Enabled || x.hub.relay == nil {
		response.Error(c, 403, "创作服务暂未开放")
		return
	}
	user, err := x.oauth.users.GetByID(ctx, uid)
	if response.ErrorFrom(c, err) {
		return
	}
	groups, err := x.keys.CreativeGroups(ctx, user)
	if response.ErrorFrom(c, err) {
		return
	}
	options, err := x.options(ctx, cfg, groups, uid, true)
	if response.ErrorFrom(c, err) {
		return
	}
	if c.Request.Method == "GET" {
		p, err := x.readPreferences(ctx, uid)
		if response.ErrorFrom(c, err) {
			return
		}
		// Include models that can be requested without naming a personal group.
		models := map[string][]string{}
		check := x.groupCheck(groups)
		for _, kind := range []string{creation.Image, creation.Video} {
			seen := map[string]bool{}
			for _, rule := range cfg.Rules {
				if rule.Kind != kind || seen[rule.Model] {
					continue
				}
				seen[rule.Model] = true
				match, _, err := cfg.Match(kind, creation.Input{Model: rule.Model})
				if err != nil {
					continue
				}
				for _, id := range match.Groups {
					if check(id, kind, match.ModelFor(id)) == nil {
						models[kind] = append(models[kind], rule.Model)
						break
					}
				}
			}
		}
		response.Success(c, gin.H{
			"platform_models":          models,
			"supports_preferred_model": true,
			"supports_group_backups":   true,
			"supports_backup_models":   true,
			"preferences":              p,
			"options":                  options,
			"defaults":                 cfg.UserDefaults(x.groupCheck(groups), func(id int64) string { return groups[id].Name }),
		})
		return
	}
	var p creation.Preferences
	if c.ShouldBindJSON(&p) != nil {
		response.BadRequest(c, "无效的个人配置")
		return
	}
	if p.Entries == nil {
		p.Entries = []creation.Favorite{}
	}
	if err := p.Validate(options); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	err = x.savePreferences(ctx, uid, &p)
	if errors.Is(err, sql.ErrNoRows) {
		response.Error(c, 409, "其他设备已更新设置，请刷新后重试")
		return
	}
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, p)
}
func (x *Creative) savePreferences(ctx context.Context, uid int64, p *creation.Preferences) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	err = x.db.QueryRowContext(ctx, `INSERT INTO creative_mcp_preferences(user_id,preferences) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET preferences=excluded.preferences,version=creative_mcp_preferences.version+1 WHERE creative_mcp_preferences.version=$3 RETURNING version`, uid, string(raw), p.Version).Scan(&p.Version)
	return err
}
func (x *Creative) history(c *gin.Context) {
	uid, ok := x.hub.libraryOwner(c)
	if !ok {
		return
	}
	items, err := x.recentCreations(c.Request.Context(), uid)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, items)
}
func (x *Creative) recentCreations(ctx context.Context, uid int64) ([]gin.H, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT g.client_name,j.created_at,j.model,j.kind,j.spec,j.group_alias,j.group_name,j.status,u.actual_cost,f.download_url
 FROM creative_mcp_jobs j JOIN mcp_oauth_grants g ON g.id=j.grant_id AND g.user_id=j.user_id
 LEFT JOIN LATERAL (SELECT actual_cost FROM usage_logs WHERE user_id=j.user_id AND api_key_id=j.key_id AND request_id='media_task_settle:'||j.task_id LIMIT 1) u ON true
 LEFT JOIN LATERAL (SELECT download_url FROM media_generation_files WHERE user_id=j.user_id AND api_key_id=j.key_id AND task_id=j.task_id AND ready AND deleted_at IS NULL ORDER BY file_id LIMIT 1) f ON true
 WHERE j.user_id=$1 ORDER BY j.created_at DESC,j.grant_id DESC,j.operation_id DESC LIMIT 10`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []gin.H{}
	for rows.Next() {
		var app, model, kind, spec, alias, name, status string
		var created time.Time
		var price *float64
		var link *string
		if err := rows.Scan(&app, &created, &model, &kind, &spec, &alias, &name, &status, &price, &link); err != nil {
			return nil, err
		}
		if link != nil {
			status = "completed"
		} else if status == "completed" {
			status = "expired"
		}
		items = append(items, gin.H{"app": app, "created_at": created, "model": model, "kind": kind, "spec": spec, "alias": alias, "group": name, "status": status, "cost": price, "url": link})
	}
	return items, rows.Err()
}
