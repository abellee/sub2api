package routes

import (
	"context"
	"errors"
	"net/http"
	"net/netip"

	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func GatewayLookup(keys *service.APIKeyService) gatewaytrial.Lookup {
	return func(ctx context.Context, h http.Header) (int64, error) {
		k, err := keys.GetByKey(ctx, middleware.GatewayCredential(h))
		if errors.Is(err, service.ErrAPIKeyNotFound) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		return k.UserID, nil
	}
}

// Only the local frontend makes this bodyless subrequest, without forwarding headers.
func RegisterGatewayDecision(r *gin.Engine, cache *redis.Client, keys *service.APIKeyService) {
	lookup := GatewayLookup(keys)
	r.GET("/_gateway_decide", func(c *gin.Context) {
		addr, err := netip.ParseAddrPort(c.Request.RemoteAddr)
		if err != nil || (!addr.Addr().IsLoopback() && !addr.Addr().IsPrivate()) || c.GetHeader("X-Forwarded-For") != "" {
			c.Status(http.StatusNotFound)
			return
		}
		gatewaytrial.Decide(c.Writer, c.Request, cache, lookup)
	})
}

func registerGatewayTrial(admin *gin.RouterGroup, cache *redis.Client, step middleware.StepUpAuthMiddleware, builtin *gatewaytrial.Traffic, build gatewaytrial.Build) {
	const path = "/gateway-trial"
	admin.GET(path, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		st, err := gatewaytrial.Current(c.Request.Context(), cache)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Gateway status unavailable")
			return
		}
		response.Success(c, struct {
			gatewaytrial.Status
			Builtin      gatewaytrial.TrafficSnapshot `json:"builtin"`
			BuiltinBuild gatewaytrial.Build           `json:"builtin_build"`
		}{st, builtin.Snapshot(), build})
	})
	admin.PUT(path, gin.HandlerFunc(step), func(c *gin.Context) {
		var p gatewaytrial.Policy
		if c.ShouldBindJSON(&p) != nil {
			response.BadRequest(c, "Invalid gateway policy")
			return
		}
		switch err := gatewaytrial.Switch(c.Request.Context(), cache, p); {
		case errors.Is(err, gatewaytrial.ErrPolicy):
			response.BadRequest(c, err.Error())
		case errors.Is(err, gatewaytrial.ErrNotReady):
			response.Error(c, http.StatusConflict, err.Error())
		case err != nil:
			response.Error(c, http.StatusServiceUnavailable, "Gateway switch unavailable")
		default:
			response.Success(c, p)
		}
	})
}
