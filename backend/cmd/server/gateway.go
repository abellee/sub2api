package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/server"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

func provideGatewayApplication(cfg *config.Config, client *ent.Client, db *sql.DB, cache *redis.Client,
	gateway *handler.GatewayHandler, openAI *handler.OpenAIGatewayHandler,
	auth middleware.APIKeyAuthMiddleware, keys *service.APIKeyService, subscriptions *service.SubscriptionService,
	ops *service.OpsService, settings *service.SettingService, resolver *service.CompositeRouteResolver,
	prompts *securityaudit.PromptService, plugins *service.PluginManager, guard *service.CostGuardService,
	billing *service.BillingCacheService, safety *service.ContentSafetyBillingService, pricing *service.PricingService,
	usage *service.UsageRecordWorkerPool, lanes *service.UsageBillingLaneCombiner, notify *service.BalanceNotifyService,
	logs *service.OpsSystemLogSink, rejects *service.OpsIngressRejectAggregator, moderation *service.ContentModerationService,
	deferred *service.DeferredService, wheel *service.TimingWheelService,
	upstream *service.OpenAIGatewayService) (*Application, error) {
	host, _, err := net.SplitHostPort(cfg.Server.Address())
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return nil, errors.New("gateway requires a loopback SERVER_HOST")
	}
	upstream.SetContentSafetyBilling(safety)
	trial := gatewaytrial.New(cache, config.RestrictedTrial(), func(ctx context.Context, h http.Header) int64 {
		k, err := keys.GetByKey(ctx, middleware.GatewayCredential(h))
		if err != nil || k == nil {
			return 0
		}
		return k.UserID
	})
	lanes.OnConflict = func() { trial.Trip("billing_conflict") }
	h := &handler.Handlers{Trial: trial, Gateway: gateway, OpenAIGateway: openAI}
	engine := server.ProvideRouter(cfg, h, nil, nil, nil, auth, nil, nil, keys, subscriptions, ops, settings, resolver, cache)
	srv := server.ProvideHTTPServer(cfg, engine)
	ctx, cancel := context.WithCancel(context.Background())
	go upstream.FollowQualityRanks(ctx, cache)
	srv.Handler = trial.Wrap(srv.Handler)
	srv.RegisterOnShutdown(cancel)
	healthClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		trial.Run(ctx, func(check context.Context) error {
			req, err := http.NewRequestWithContext(check, http.MethodGet, "http://"+srv.Addr+"/health", nil)
			if err != nil {
				return err
			}
			resp, err := healthClient.Do(req)
			if err != nil {
				return err
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return errors.New("gateway health check failed")
			}
			return db.PingContext(check)
		})
	}()
	return &Application{Server: srv, PromptAudit: prompts, PluginManager: plugins, CostGuard: guard, Cleanup: func() {
		cancel()
		<-done
		usage.Stop()
		lanes.Stop()
		deferred.Stop()
		wheel.Stop()
		notify.Stop()
		moderation.Stop()
		safety.Close()
		billing.Stop()
		subscriptions.Stop()
		pricing.Stop()
		guard.Stop()
		plugins.Stop()
		upstream.CloseOpenAIWSPool()
		keys.StopSyncIsolation()
		keys.StopAuthCacheInvalidationSubscriber()
		ops.StopRuntimeSettingsRefresh()
		rejects.Stop()
		logs.Stop()
		stopCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = prompts.Shutdown(stopCtx)
		_ = cache.Close()
		_ = client.Close()
	}}, nil
}
