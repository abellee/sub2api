package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usageCreditStub struct {
	service.UsageLogRepository
	calls int
}

func (s *usageCreditStub) ApplyUsageCredit(_ context.Context, r *service.UsageCreditRequest) (*service.UsageCreditResult, error) {
	s.calls++
	return &service.UsageCreditResult{}, nil
}
func TestUsageCreditRequiresInternalTokenAndStrictMoney(t *testing.T) {
	valid := `{"user_id":2,"api_key_id":3,"request_id":"request","effect_id":"credit","event_id":"event","item_id":4,"amount":"0.1","remaining_credit":"0.9"}`
	for _, tc := range []struct {
		token, body string
		status      int
	}{{"wrong", valid, 401}, {"", valid, 401}, {"secret", `{"table":"users","balance":100}`, 400}, {"secret", valid + ` {}`, 400}, {"secret", strings.Replace(valid, `"0.1"`, `"-1"`, 1), 400}, {"secret", strings.Replace(valid, `"0.1"`, `"0.000000001"`, 1), 400}, {"secret", valid, 200}} {
		repo := &usageCreditStub{}
		h := &UsageHandler{usageService: service.NewUsageService(repo, nil, nil, nil)}
		r := gin.New()
		r.POST("/credit", h.ApplyUsageCredit("secret"))
		req := httptest.NewRequest(http.MethodPost, "/credit", strings.NewReader(tc.body))
		req.Header.Set("X-Internal-Token", tc.token)
		req.Header.Set("Authorization", "Bearer admin-jwt")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, w.Body.String())
		if tc.status != 200 {
			require.Zero(t, repo.calls)
		} else {
			require.Equal(t, 1, repo.calls)
		}
	}
}
