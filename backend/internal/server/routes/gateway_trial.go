package routes

import (
	"errors"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func registerGatewayTrial(admin *gin.RouterGroup, cache *redis.Client, step middleware.StepUpAuthMiddleware, builtin *gatewaytrial.Traffic) {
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
			Builtin gatewaytrial.TrafficSnapshot `json:"builtin"`
		}{st, builtin.Snapshot()})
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
