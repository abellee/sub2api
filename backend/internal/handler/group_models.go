package handler

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Only expose configured, active entries. Disabled lists can retain old values.
type groupModelList struct {
	Group            string   `json:"group"`
	Aliases          []string `json:"aliases,omitempty"`
	AllowlistEnabled bool     `json:"allowlist_enabled"`
	Models           []string `json:"models"`
}

func groupModels(g *service.Group) groupModelList {
	result := groupModelList{Group: g.Name, AllowlistEnabled: g.ModelAllowlist.Enabled, Models: []string{}}
	if result.AllowlistEnabled && len(g.ModelAllowlist.Models) > 0 {
		result.Models = g.ModelAllowlist.Models
	}
	return result
}

func (h *APIKeyHandler) GetGroupModels(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	g, err := h.apiKeyService.GetAvailableGroup(c.Request.Context(), subject.UserID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	list := groupModels(g)
	if c.Query("include_providers") != "true" {
		response.Success(c, list)
		return
	}
	providers := make(map[string]string)
	for _, model := range list.Models {
		if !strings.Contains(model, "*") {
			providers[model] = service.AggregateModelProvider(g, model)
		}
	}
	response.Success(c, struct {
		groupModelList
		Providers map[string]string `json:"providers"`
	}{list, providers})
}

// The media catalog can contain inferred models and specifications. Only use
// the binding and permission checks here, never the generated catalog.
func (x *Creative) listGroupModels(cfg creation.Config, allowed map[int64]*service.Group, prefs creation.Preferences, name string) (any, error) {
	name = strings.TrimSpace(name)
	aliases := make(map[int64][]string)
	var selected int64
	if prefs.Custom {
		for _, f := range prefs.Entries {
			aliases[f.ID] = append(aliases[f.ID], f.Alias)
			if strings.EqualFold(f.Alias, name) {
				selected = f.ID
			}
		}
	}
	groups := []groupModelList{}
	for _, b := range x.hub.bindings.List() {
		g := allowed[b.GroupID]
		if g == nil {
			continue
		}
		if selected != 0 {
			if selected != g.ID {
				continue
			}
		} else if name != "" && !strings.EqualFold(g.Name, name) {
			continue
		}
		for _, kind := range creation.Kinds {
			if cfg.Defaults[kind].Enabled && checkCreativeGroup(g, b, kind, "") == nil {
				row := groupModels(g)
				row.Aliases = aliases[g.ID]
				groups = append(groups, row)
				break
			}
		}
	}
	if name != "" && len(groups) == 0 {
		return nil, creativeIssue("未找到可用的创作分组，请核对个人分组名称或实际分组名称。")
	}
	return gin.H{"groups": groups}, nil
}
