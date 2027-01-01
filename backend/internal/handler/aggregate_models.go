package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Explicit model names are public aliases. Expand patterns only against the
// member's own catalog; never advertise wildcard expressions as callable IDs.
func (h *GatewayHandler) aggregateModels(c *gin.Context, groups []*service.Group) []string {
	seen := make(map[string]bool)
	var result []string
	add := func(model string) {
		id := strings.ToLower(model)
		if !seen[id] && !strings.Contains(model, "*") {
			seen[id] = true
			result = append(result, model)
		}
	}
	for _, g := range groups {
		patterns := false
		for _, id := range g.ModelAllowlist.Models {
			if strings.Contains(id, "*") {
				patterns = true
				continue
			}
			add(id)
		}
		if !patterns {
			continue
		}
		ctx := c.Request.Context()
		var source []string
		if g.Platform == service.PlatformComposite {
			source = h.compositeAvailableModels(ctx, &g.ID, "", true)
		} else {
			source = h.gatewayService.GetAvailableModels(ctx, &g.ID, g.Platform)
		}
		for _, id := range modelListingSource(g.Platform, source, defaultModelIDsForPlatform(g.Platform)) {
			if g.ModelAllowlist.Allows(id) {
				add(id)
			}
		}
	}
	return result
}
