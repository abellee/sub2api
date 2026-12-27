package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type uploadConfigRepo struct{ service.R2AccountRepository }

func (uploadConfigRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	return nil, nil
}

func TestGatewayDirectUpload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	cfg := &config.Config{Gateway: config.GatewayConfig{MaxBodySize: 1 << 20}}
	svc := service.NewR2BucketService(uploadConfigRepo{}, nil, cfg, nil)
	handlers := &handler.Handlers{
		Admin:   &handler.AdminHandlers{R2Buckets: &admin.R2BucketHandler{Service: svc}},
		Gateway: &handler.GatewayHandler{}, OpenAIGateway: &handler.OpenAIGatewayHandler{}, AsyncImage: handler.NewAsyncImageHandler(nil, nil),
	}
	auth := func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer test-key" {
			c.AbortWithStatus(401)
			return
		}
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 11, UserID: 2, User: &service.User{ID: 2}})
	}
	RegisterGatewayRoutes(r, handlers, auth, nil, nil, nil, nil, nil, cfg)
	call := func(method, path, body, auth string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", auth)
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}
	for _, tc := range [][2]string{{"POST", "/v1/uploads"}, {"POST", "/v1/uploads/upload_1/complete"}, {"DELETE", "/v1/uploads/upload_1"}} {
		require.Equal(t, http.StatusUnauthorized, call(tc[0], tc[1], "", "").Code)
	}
	w := call("POST", "/v1/uploads", `{"size":5,"mime_type":"image/png"}`, "Bearer test-key")
	require.Equal(t, 403, w.Code)
	require.Contains(t, w.Body.String(), "UPLOAD_DISABLED")
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	w = call("POST", "/v1/uploads", `{"size":"oops"}`, "Bearer test-key")
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "UPLOAD_REQUEST")
}
