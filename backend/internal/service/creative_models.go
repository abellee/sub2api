package service

import (
	"context"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
)

// CreativeMediaModels uses explicit group models first. Only unrestricted and
// wildcard groups need the gateway's cached account model catalog.
func (s *GatewayService) CreativeMediaModels(ctx context.Context, g *Group, videoOnly bool) (images, videos []string) {
	names := g.ModelAllowlist.Models
	if !g.ModelAllowlist.Enabled {
		names = nil
	}
	if len(names) == 0 || slices.ContainsFunc(names, func(m string) bool { return strings.Contains(m, "*") }) {
		var catalog []string
		if s != nil {
			catalog = s.GetAvailableModels(ctx, &g.ID, g.Platform)
		}
		if catalog == nil {
			catalog = defaultModelsListCandidateIDs(g.Platform)
			if g.Platform == PlatformOpenAI {
				catalog = append(catalog, xai.DefaultImagineVideoModel)
			}
		}
		names = slices.Concat(names, catalog)
	}
	for _, price := range g.ModelPricing {
		switch price.BillingMode {
		case BillingModeImage:
			images = append(images, price.Models...)
		case BillingModeVideo:
			videos = append(videos, price.Models...)
		}
	}
	// Video-only bindings may expose arbitrary upstream aliases without
	// "video" in the name. The explicit allowlist defines their catalog.
	for i, name := range names {
		name = strings.TrimPrefix(name, "models/")
		m := strings.ToLower(name)
		switch {
		case videoOnly && g.ModelAllowlist.Enabled && i < len(g.ModelAllowlist.Models),
			CanonicalGrokImagineVideoPriceFamily(m) != "", strings.Contains(m, "-video"), strings.HasPrefix(m, "video-"),
			strings.HasPrefix(m, "seedance"), strings.HasPrefix(m, "h3-"), strings.HasPrefix(m, "happywan-"), m == "omni-1.2-flash",
			strings.HasPrefix(m, "veo-"), strings.HasPrefix(m, "sora-"):
			videos = append(videos, name)
		case IsGPTImageGenerationModel(m), xai.IsGrokImagineModel(m), strings.Contains(m, "-image"), strings.HasPrefix(m, "image-"),
			strings.Contains(m, "nano-banana"), strings.HasPrefix(m, "seedream"), strings.HasPrefix(m, "dall-e"):
			images = append(images, name)
		}
	}
	return images, videos
}
