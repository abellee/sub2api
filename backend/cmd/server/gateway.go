package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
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
	"github.com/Wei-Shaw/sub2api/internal/server/routes"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func provideGatewayApplication(buildInfo handler.BuildInfo, cfg *config.Config, client *ent.Client, db *sql.DB, cache *redis.Client,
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
	trial := gatewaytrial.New(cache, config.RestrictedTrial(), routes.GatewayLookup(keys))
	build := buildInfo.GatewayBuild()
	trial.Build = &build
	lanes.OnConflict = func(requestID string, err error) {
		trial.Trip("billing_conflict", handler.NewGatewayFailure(requestID, "usage_billing_request_conflict", err.Error()))
	}
	h := &handler.Handlers{Trial: trial, Gateway: gateway, OpenAIGateway: openAI}
	engine := server.ProvideRouter(cfg, h, nil, nil, nil, auth, nil, nil, keys, subscriptions, ops, settings, resolver, cache)
	srv := server.ProvideHTTPServer(cfg, engine)
	ctx, cancel := context.WithCancel(context.Background())
	rulesDone, err := upstream.FollowQualityRanks(ctx, cache)
	if err != nil {
		cancel()
		return nil, err
	}
	srv.Handler = trial.Wrap(srv.Handler)
	srv.RegisterOnShutdown(cancel)
	healthClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		trial.Run(ctx, func(check context.Context) *gatewaytrial.Failure {
			id := uuid.NewString()
			req, err := http.NewRequestWithContext(check, http.MethodGet, "http://"+srv.Addr+"/health", nil)
			if err != nil {
				failure := handler.NewGatewayFailure(id, "health_request", err.Error())
				return &failure
			}
			req.Header.Set("X-Request-ID", id)
			resp, err := healthClient.Do(req)
			if err != nil {
				failure := handler.NewGatewayFailure(id, "health_request", err.Error())
				return &failure
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, service.OpsErrorLogQueueBodyMaxBytes+1))
				failure := handler.NewGatewayFailure(id, "health_http", string(body))
				failure.Status = resp.StatusCode
				return &failure
			}
			if err := db.PingContext(check); err != nil {
				failure := handler.NewGatewayFailure("", "database_ping", err.Error())
				return &failure
			}
			return nil
		})
	}()
	return &Application{Server: srv, PromptAudit: prompts, PluginManager: plugins, CostGuard: guard, Cleanup: func() {
		cancel()
		<-done
		<-rulesDone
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
