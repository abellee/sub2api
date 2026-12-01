package handler

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestMediaHubPrecheckUsesRequestedQuantityAndSpecs(t *testing.T) {
	v := inflightEstimate(mediahub.Binding{EstimateKind: "video"}, "muse-video", []byte(`{"duration":60,"resolution":"720p"}`))
	require.Equal(t, 60, v.VideoDurationSeconds)
	require.Equal(t, "720p", v.VideoResolution)
	v = inflightEstimate(mediahub.Binding{EstimateKind: "video"}, "seedance", []byte(`{"duration":3.5}`))
	require.Equal(t, 4, v.VideoDurationSeconds)
	i := inflightEstimate(mediahub.Binding{EstimateKind: "image"}, "image", []byte(`{"n":3,"size":"2048x2048"}`))
	require.Equal(t, 3, i.Units)
	require.Equal(t, "2048x2048", i.ImageSize)
	i = inflightEstimate(mediahub.Binding{}, "gemini", []byte(`{"generationConfig":{"candidateCount":2,"imageConfig":{"imageSize":"4K"}}}`))
	require.Equal(t, 2, i.Units)
	require.Equal(t, "4K", i.ImageSize)
}

func TestMediaHubPrecheckReleasesOnlyAfterSuccessfulSettlementOrFailure(t *testing.T) {
	for _, status := range []string{"succeeded", "failed"} {
		t.Run(status, func(t *testing.T) {
			cache := newHandlerInflightCache(10)
			cfg := &config.Config{}
			cfg.Billing.InflightReservation.Enabled = true
			billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			res, err := billing.ReserveInflight(context.Background(), &service.User{ID: 2}, nil, nil, 6)
			require.NoError(t, err)
			id := res.KeepForAsync()
			res.HandlerDone()
			require.Equal(t, 1, cache.count())
			fail := true
			h := &MediaHubRelayHandler{oai: &OpenAIGatewayHandler{billingCacheService: billing}, billingSink: mediaResultSinkFunc(func(mediahub.SettleRequest) error {
				if fail {
					return errors.New("temporary settlement failure")
				}
				return nil
			})}
			chain := &mediaHubSettleChain{h: h}
			req := mediahub.SettleRequest{UserID: 2, TaskID: "mtask_2", Status: status, ReservationID: id}
			require.Error(t, chain.Settle(req))
			require.Equal(t, 1, cache.count(), "retry must retain hold")
			fail = false
			require.NoError(t, chain.Settle(req))
			require.NoError(t, chain.Settle(req))
			require.Zero(t, cache.count())
		})
	}
}
