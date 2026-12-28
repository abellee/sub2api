package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaHubPrecheckPreservesBalanceMessage(t *testing.T) {
	settings := service.NewSettingService(&staticHandlerSettingRepo{values: map[string]string{
		service.SettingKeyCostGuardEnabled:         "true",
		service.SettingKeyCostGuardErrorStatusCode: "403",
		service.SettingKeyCostGuardErrorMessage:    "余额不足，请充值",
	}}, nil)
	guard := service.NewCostGuardService(settings)
	t.Cleanup(guard.Stop)
	require.NoError(t, guard.Start(context.Background()))
	cfg := &config.Config{}
	cfg.Billing.InflightReservation.Enabled = true
	cache := newHandlerInflightCache(0.65)
	billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	gateway := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, billing, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	t.Cleanup(gateway.CloseOpenAIWSPool)
	price := 1.0
	group := &service.Group{ID: 3, RateMultiplier: 1, VideoPrice720P: &price, ImagePrice1K: &price}
	key := &service.APIKey{ID: 2, User: &service.User{ID: 2}, Group: group, GroupID: &group.ID}
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	require.NoError(t, bindings.Put(mediahub.Binding{GroupID: group.ID, SchemaID: "image", VideoSchemaID: "video", Enabled: true}))
	relay := &MediaHubRelayHandler{bindings: bindings, oai: &OpenAIGatewayHandler{gatewayService: gateway, billingCacheService: billing}}
	controller := &MediaHubController{bindings: bindings, relay: relay}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyAPIKey), key) })
	router.POST("/v1/videos", func(c *gin.Context) { controller.TryStandardVideo(c) })
	router.POST("/v1/images/generations", func(c *gin.Context) { controller.TryStandardImage(c, false) })
	for path, body := range map[string]string{
		"/v1/videos":             `{"model":"seedance","resolution":"720p","duration":4}`,
		"/v1/images/generations": `{"model":"gpt-image-2","size":"1024x1024"}`,
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusForbidden, rec.Code)
			require.Equal(t, "1", rec.Result().Header.Get("X-Sub2api-Error-Handled"))
			require.JSONEq(t, `{"error":{"type":"cost_precheck_failed","message":"余额不足，请充值"}}`, rec.Body.String())
			require.Zero(t, cache.count())
		})
	}
}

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
