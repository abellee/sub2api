//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestInflightEstimate_FixedFeesMatchSettlement(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, model, tier string
		mode              BillingMode
		kind              InflightEstimateKind
		price             float64
		count, seconds    int
		want              float64
	}{
		{"muse", "muse-video", "720p", BillingModeVideo, InflightEstimateVideo, .03, 1, 60, 1.8},
		{"omni", "omni-1.2-flash", "720p", BillingModeVideo, InflightEstimateVideo, .1, 1, 15, 1.5},
		{"seedance480", "seedance-2.5", "480p", BillingModeVideo, InflightEstimateVideo, .6, 2, 30, 36},
		{"seedance720", "seedance-2.5", "720p", BillingModeVideo, InflightEstimateVideo, .6, 1, 30, 18},
		{"video per request", "muse-video", "720p", BillingModePerRequest, InflightEstimateVideo, .05, 2, 60, .1},
		{"image channel beats catalog", "gpt-image-1", "1K", BillingModeImage, InflightEstimateImage, .01, 3, 0, .03},
		{"image2K", "custom-image", "2K", BillingModeImage, InflightEstimateImage, .12, 2, 0, .24},
		{"text per request", "neon", "", BillingModePerRequest, InflightEstimateToken, .11, 1, 0, .11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groupID := int64(170)
			cache := newEmptyChannelCache()
			cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: tc.model}] = &ChannelModelPricing{
				BillingMode: tc.mode, Intervals: []PricingInterval{{TierLabel: tc.tier, PerRequestPrice: &tc.price}},
			}
			if tc.tier == "" {
				cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: tc.model}].PerRequestPrice = &tc.price
			}
			cache.channelByGroupID[groupID] = &Channel{ID: 34, Status: StatusActive}
			cache.loadedAt = time.Now()
			cs := &ChannelService{}
			cs.cache.Store(cache)
			svc := newInflightEstimateGateway(t, cs)
			key := &APIKey{User: &User{ID: 2}, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1}}
			req := InflightEstimateRequest{Model: tc.model, Kind: tc.kind, Units: tc.count, ImageSize: tc.tier, VideoResolution: tc.tier, VideoDurationSeconds: tc.seconds, FixedOnly: tc.kind == InflightEstimateToken}
			got, priced := svc.EstimateInflightReservation(ctx, key, req)
			require.True(t, priced)
			require.InDelta(t, tc.want, got, 1e-10)
			media := &OpenAIGatewayService{billingService: svc.billingService, resolver: svc.resolver}
			var settled *CostBreakdown
			if tc.kind == InflightEstimateVideo {
				settled = media.calculateOpenAIVideoCost(ctx, tc.model, key, &OpenAIForwardResult{VideoCount: tc.count, VideoDurationSeconds: tc.seconds, VideoResolution: tc.tier}, 1)
			} else if tc.kind == InflightEstimateImage {
				settled = media.calculateOpenAIImageCost(ctx, tc.model, key, &OpenAIForwardResult{ImageCount: tc.count, ImageSize: tc.tier}, 1)
			} else {
				var err error
				settled, err = svc.billingService.CalculateCostUnified(CostInput{Ctx: ctx, Model: tc.model, GroupID: &groupID, Group: key.Group, RequestCount: tc.count, RateMultiplier: 1, Resolver: svc.resolver})
				require.NoError(t, err)
			}
			require.InDelta(t, settled.ActualCost, got, 1e-10)
		})
	}
}

func TestInflightEstimate_FixedOnlySkipsTokensAndHonorsMediaRates(t *testing.T) {
	svc := newInflightEstimateGateway(t, nil)
	gid := int64(2)
	price := .6
	key := &APIKey{User: &User{ID: 2}, GroupID: &gid, Group: &Group{ID: gid, RateMultiplier: 2, VideoRateIndependent: true, VideoRateMultiplier: .25,
		ModelPricing: []ChannelModelPricing{{Models: []string{"seedance-2.5"}, BillingMode: BillingModeVideo, PerRequestPrice: &price}}}}
	got, ok := svc.EstimateInflightReservation(context.Background(), key, InflightEstimateRequest{Model: "seedance-2.5", Kind: InflightEstimateVideo, VideoDurationSeconds: 30})
	require.True(t, ok)
	require.InDelta(t, 4.5, got, 1e-10)
	key.Group.VideoRateIndependent = false
	d := svc.inflightEstimateDeps()
	d.userGroupRate = func(context.Context, int64, int64, float64) float64 { return .5 }
	got, ok = d.estimate(context.Background(), key, InflightEstimateRequest{Model: "seedance-2.5", Kind: InflightEstimateVideo, VideoDurationSeconds: 30})
	require.True(t, ok)
	require.InDelta(t, 9, got, 1e-10, "user discount must apply")
	for _, model := range []string{"claude-sonnet-4-5", "unknown"} {
		got, ok := svc.EstimateInflightReservation(context.Background(), key, InflightEstimateRequest{Model: model, FixedOnly: true, Body: []byte("invalid JSON"), BodyBytes: 10_000_000})
		require.True(t, ok)
		require.Zero(t, got, "token estimation must stay disabled")
	}
	d.accountMappedModels = func(context.Context, *APIKey, string) []string {
		t.Fatal("known token price must not scan accounts")
		return nil
	}
	got, ok = d.estimate(context.Background(), key, InflightEstimateRequest{Model: "claude-sonnet-4-5", FixedOnly: true})
	require.True(t, ok)
	require.Zero(t, got)
}

func TestInflightReservation_AsyncSurvivesHandlerAndReleasesAfterRestart(t *testing.T) {
	withCostGuard(t, true)
	cache := newMemInflightCache(25)
	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{MaxReservationUSD: .1, TTLSeconds: 60}
	svc := NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(svc.Stop)
	ctx := context.Background()
	user := &User{ID: 2}
	res, err := svc.ReserveInflight(ctx, user, nil, nil, 18)
	require.NoError(t, err)
	require.Equal(t, 18.0, res.Amount(), "fixed fees must not be capped")
	id := res.KeepForAsync()
	require.NotEmpty(t, id)
	require.Equal(t, id, res.KeepForAsync())
	res.HandlerDone()
	require.Equal(t, 1, cache.count())
	require.WithinDuration(t, res.deadline, cache.exp[id], time.Second)
	_, err = svc.ReserveInflight(ctx, user, nil, nil, 8)
	require.ErrorIs(t, err, ErrInsufficientBalance)
	restarted := NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(restarted.Stop)
	require.NoError(t, restarted.ReleaseAsyncInflight(ctx, user.ID, id))
	require.NoError(t, restarted.ReleaseAsyncInflight(ctx, user.ID, id))
	require.Zero(t, cache.count())
}
