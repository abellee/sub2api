package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestGatewayTrialErrorCapture(t *testing.T) {
	t.Setenv("SUB2API_ROLE", "gateway")
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	g := gatewaytrial.New(client, true, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); g.Run(ctx, func(context.Context) *gatewaytrial.Failure { return nil }) }()
	defer func() { cancel(); <-done }()
	require.Eventually(t, func() bool {
		return gatewaytrial.Switch(ctx, client, gatewaytrial.Policy{Mode: gatewaytrial.Users, Users: []int64{2}}) == nil
	}, time.Second, 10*time.Millisecond)
	router := gin.New()
	router.Use(middleware.RequestLogger(), middleware.ClientRequestID(), GatewayOpsErrorLogger(nil, g))
	router.POST("/v1/messages", func(c *gin.Context) {
		switch c.Query("kind") {
		case "balance":
			markOpsUserBalanceError(c, &service.CostGuardRejectedError{StatusCode: 503})
		case "provider":
			service.SetOpsUpstreamError(c, 503, "unavailable", "")
		case "local":
			markOpsRoutingCapacityLimitedIfNoAvailable(c, fmt.Errorf("%w: pool=0 credential=fixture123", service.ErrNoAvailableAccounts))
		case "panic":
			panic("unexpected panic")
		}
		c.JSON(503, gin.H{"error": gin.H{"code": "queue_full", "message": "queue busy Bearer hideMe", "api_key": "hideAlso"}})
	})
	send := func(kind string, n int) string {
		req := httptest.NewRequest(http.MethodPost, "/v1/messages?kind="+kind, strings.NewReader("private request text"))
		req.Header.Set("Authorization", "Bearer fixture123")
		req.Header.Set("X-Request-ID", fmt.Sprintf("request-%d", n))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, 503, rec.Code)
		return rec.Header().Get("X-Client-Request-ID")
	}
	for i := range 6 {
		send("balance", i)
		send("provider", i)
	}
	require.PanicsWithValue(t, "unexpected panic", func() { send("panic", 0) })
	var clientID string
	for n := 1; n <= 4; n++ {
		clientID = send("local", n)
	}
	var st gatewaytrial.Status
	require.Eventually(t, func() bool {
		var err error
		st, err = gatewaytrial.Current(ctx, client)
		return err == nil && st.Warning == "local_errors" && st.Mode == gatewaytrial.Users && st.Ready && st.RolledBackAt == 0
	}, time.Second, 10*time.Millisecond)
	require.Len(t, st.Failures, 5)
	require.Equal(t, "panic", st.Failures[0].Code)
	require.Equal(t, "unexpected panic", st.Failures[0].Raw)
	last := st.Failures[4]
	require.Equal(t, "request-4", last.RequestID)
	require.NotEmpty(t, clientID)
	require.Equal(t, clientID, last.ClientRequestID)
	require.Equal(t, 503, last.Status)
	require.Equal(t, "queue_full", last.Code)
	require.Contains(t, last.Raw, "pool=0")
	require.NotContains(t, last.Raw, "fixture123")
	require.Contains(t, last.Response, "queue busy")
	require.NotContains(t, last.Response, "hide")
	require.NotContains(t, last.Raw, "hide")
	require.NotContains(t, last.Raw, "private request text")
	require.True(t, NewGatewayFailure("req", "", strings.Repeat("a", opsCaptureWriterLimit+1)).Truncated)
}
