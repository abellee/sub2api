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

type itemBalanceStub struct {
	service.UsageLogRepository
	calls int
}

func (s *itemBalanceStub) ApplyItemBalance(_ context.Context, r *service.ItemBalanceRequest) error {
	s.calls++
	return nil
}
func TestItemBalanceRequiresInternalTokenAndStrictMoney(t *testing.T) {
	valid := `{"user_id":2,"effect_id":"credit","event_id":"event","item_id":4,"amount":"0.1"}`
	for _, tc := range []struct {
		token, body string
		status      int
	}{{"wrong", valid, 401}, {"", valid, 401}, {"secret", `{"table":"users","balance":100}`, 400}, {"secret", valid + ` {}`, 400}, {"secret", strings.Replace(valid, `"0.1"`, `"-1"`, 1), 400}, {"secret", strings.Replace(valid, `"0.1"`, `"0.000000001"`, 1), 400}, {"secret", valid, 200}} {
		repo := &itemBalanceStub{}
		h := &UsageHandler{usageService: service.NewUsageService(repo, nil, nil, nil)}
		r := gin.New()
		r.POST("/credit", h.ApplyItemBalance("secret"))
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
