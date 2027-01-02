package service

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// Units is output images or seconds of video. A reference image is never an output.
type MediaGenerationSpec struct {
	Video bool
	Size  string
	Units int
}

func ImageGenerationSpec(size string, count int) MediaGenerationSpec {
	// Preserve omitted sizes until we know the candidate's settlement path.
	if size != "" {
		size = NormalizeImageBillingTierOrDefault(size)
	}
	return MediaGenerationSpec{Size: size, Units: max(1, count)}
}

func VideoGenerationSpec(resolution string, seconds int) MediaGenerationSpec {
	size, ok := LookupVideoBillingResolution(resolution)
	if !ok {
		size = strings.ToLower(strings.TrimSpace(resolution))
		if size == "" || len(size) > 32 {
			size = VideoBillingResolution480P
		}
	}
	return MediaGenerationSpec{Video: true, Size: size, Units: NormalizeVideoBillingDurationSecondsOrDefault(seconds)}
}

func aggregateMediaRequest(route, model, contentType string, body []byte) *MediaGenerationSpec {
	switch route {
	case GroupProtocolGoogle:
		if !IsGeminiGenerationRequest(body, model) {
			return nil
		}
	case AggregateImages, AggregateVideos, AggregateSeedance, AggregateMediaRelay:
	default:
		return nil
	}
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		body, _ = MediaImageMultipartMetadata(body, contentType)
	}
	duration := gjson.GetBytes(body, "duration")
	if route == AggregateMediaRelay && !duration.Exists() {
		duration = gjson.GetBytes(body, "duration_seconds")
		if !duration.Exists() {
			duration = gjson.GetBytes(body, "seconds")
		}
	}
	resolution := gjson.GetBytes(body, "resolution").String()
	if route == AggregateVideos || route == AggregateSeedance || (route == AggregateMediaRelay &&
		(duration.Exists() || strings.Contains(strings.ToLower(model), "video") || strings.Contains(strings.ToLower(model), "seedance"))) {
		spec := VideoGenerationSpec(resolution, int(math.Ceil(duration.Float())))
		return &spec
	}
	size := gjson.GetBytes(body, "size").String()
	if size == "" {
		size = resolution
	}
	if size == "" {
		size = GeminiImageSize(body)
	}
	spec := ImageGenerationSpec(size, RequestedImageCount(body))
	return &spec
}

func IsGeminiGenerationRequest(body []byte, model string) bool {
	name := strings.TrimPrefix(strings.ToLower(model), "models/")
	return strings.HasPrefix(name, "nano-banana") || strings.HasPrefix(name, "imagen-") || isGeminiImageGenerationIntent(body, model)
}

// Per-task outcomes are separate from channel TTFT, submission and polling metrics.
type AggregateMediaHistory interface {
	RecordMediaOutcome(ctx context.Context, groupID int64, model, task string, sample MediaOutcome) error
	MediaOutcomes(ctx context.Context, ids []int64, model string) (map[int64][]MediaOutcome, error)
}

type MediaOutcome struct {
	Spec    MediaGenerationSpec
	Success bool
	Millis  int64
}

func (s *APIKeyService) RecordMediaOutcome(ctx context.Context, groupID int64, model, task string, sample MediaOutcome) {
	if s == nil || s.aggregateMediaHistory == nil || groupID <= 0 || model == "" || task == "" {
		return
	}
	// Routing history is best effort. Never cause a settlement or generation retry.
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 250*time.Millisecond)
	defer cancel()
	_ = s.aggregateMediaHistory.RecordMediaOutcome(ctx, groupID, model, task, sample)
}

func mediaMetrics(samples []MediaOutcome, spec MediaGenerationSpec) AggregateMetric {
	var m AggregateMetric
	var durations []int64
	for _, sample := range samples {
		if !sample.Success {
			m.Errors++
			continue
		}
		m.Success++
		if sample.Spec == spec && sample.Millis > 0 {
			durations = append(durations, sample.Millis)
		}
	}
	if n := len(durations); n >= AggregateMinSamples {
		slices.Sort(durations)
		m.Latency = (float64(durations[(n-1)/2]) + float64(durations[n/2])) / 2
	}
	return m
}

func (s *APIKeyService) rankMedia(ctx context.Context, key *APIKey, model string, spec MediaGenerationSpec, candidates []aggregateCandidate, ids []int64) (string, map[int64]AggregateMetric) {
	strategy := key.Aggregate.Strategy
	if strategy == "rate" && s.aggregateMediaGateway != nil && s.aggregateMediaGateway.billingService != nil {
		// Never mix an output-token unit price with a whole-job quote.
		var tokenPriced bool
		for i, c := range candidates {
			g := c.group
			k := *key
			k.Group, k.GroupID = g, &g.ID
			base := s.aggregateRates.Resolve(ctx, key.UserID, g.PolicyGroupID(), g.RateMultiplier)
			cost, tokens, ok := s.aggregateMediaGateway.mediaQuote(ctx, &k, c.route, model, spec, base)
			if !ok || (i > 0 && tokens != tokenPriced) {
				strategy = "available"
				break
			}
			tokenPriced = tokens
			candidates[i].rate = cost
		}
		if strategy == "rate" {
			return strategy, nil
		}
	}
	if s.aggregateMediaHistory == nil {
		return "available", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	history, _ := s.aggregateMediaHistory.MediaOutcomes(ctx, ids, model)
	metrics := make(map[int64]AggregateMetric, len(ids))
	for _, id := range ids {
		m := mediaMetrics(history[id], spec)
		metrics[id] = m
		// A median for only one side is not a speed comparison.
		if strategy == "speed" && m.Latency == 0 {
			strategy = "available"
		}
	}
	if strategy != "speed" {
		strategy = "available"
	}
	return strategy, metrics
}

// Reuse settlement's pricing precedence, independent multipliers and per-call vs
// per-second rules. No reservation, usage write or account selection takes place.
func (s *OpenAIGatewayService) mediaQuote(ctx context.Context, key *APIKey, route, model string, spec MediaGenerationSpec, base float64) (float64, bool, bool) {
	if route != AggregateMediaRelay && route != AggregateVideos && route != AggregateSeedance && key.Group.Platform != PlatformGrok {
		mapping := s.ResolveChannelMapping(ctx, *key.GroupID, model)
		if mapping.MappedModel != "" && mapping.BillingModelSource != BillingModelSourceRequested {
			model = mapping.MappedModel
		}
	}
	pricing := s.resolveOpenAIChannelPricing(ctx, model, key)
	byToken := pricing != nil && pricing.Mode == BillingModeToken && (spec.Video || !imageCountBillingApplies(key, true))
	if byToken || route == AggregateSeedance {
		// Native Seedance reports completion tokens only. Compare the same unit
		// for the same model, without guessing a final token count.
		if !byToken {
			return 0, false, false
		}
		rate, imageRate := computePeakAwareMultipliers(key, base, inflightPricingAt(ctx))
		tokens := UsageTokens{OutputTokens: 1000}
		if !spec.Video {
			tokens.ImageOutputTokens = tokens.OutputTokens
		}
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: model, GroupID: key.GroupID, Group: key.Group, Tokens: tokens,
			RateMultiplier: rate, Resolver: s.resolver, Resolved: pricing,
		})
		if err != nil || cost == nil || cost.TotalCost <= 0 {
			return 0, true, false
		}
		if !spec.Video {
			applyIndependentImageTokenRate(key, cost, rate, imageRate)
		}
		return cost.ActualCost, true, true
	}
	var cost *CostBreakdown
	if spec.Video {
		result := &OpenAIForwardResult{VideoCount: 1, VideoResolution: spec.Size, VideoDurationSeconds: spec.Units}
		cost = s.calculateOpenAIVideoCost(ctx, model, key, result, resolveVideoRateMultiplier(key, base))
	} else {
		// mediaHubUsageResult defaults missing sizes to 1K. Native image
		// billing uses its own fallback until the output dimensions are known.
		if route == AggregateMediaRelay && spec.Size == "" {
			spec.Size = ImageBillingSize1K
		}
		result := &OpenAIForwardResult{ImageEndpoint: true, ImageCount: spec.Units, ImageSize: spec.Size}
		cost = s.calculateOpenAIImageCost(ctx, model, key, result, resolveImageRateMultiplier(key, base))
	}
	if cost == nil {
		return 0, false, false
	}
	return cost.ActualCost, false, true
}
