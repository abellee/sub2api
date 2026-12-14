package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIdleTrialBalancesPage(t *testing.T) {
	r := gin.New()
	h := NewUserHandler(newStubAdminService(), nil, nil, nil, nil, nil, nil)
	r.GET("/users/idle-trial-balances", h.GetIdleTrialBalances)
	for _, tc := range []struct {
		query  string
		status int
		want   string
	}{
		{"", 200, `"page":0`}, {"?page=2&page_size=100", 200, `"page":2`},
		{"?page=0", 400, "Invalid page"}, {"?page=abc", 400, "Invalid page"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users/idle-trial-balances"+tc.query, nil))
		require.Equal(t, tc.status, w.Code)
		require.Contains(t, w.Body.String(), tc.want)
	}
}

func TestIdleTrialRecoveryConfirmation(t *testing.T) {
	h := NewUserHandler(newStubAdminService(), nil, nil, nil, nil, nil, nil)
	for _, tc := range []struct {
		body  string
		admin bool
		want  int
	}{
		{`{"day":"2026-12-14"}`, true, 400},
		{`{"day":"2026-12-14","confirmed":false}`, true, 400},
		{`{"day":"2026-02-31","confirmed":true}`, true, 400},
		{`{"day":"2026-12-14","confirmed":true}`, false, 403},
		{`{"day":"2026-12-14","confirmed":true}`, true, 200},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/recover", strings.NewReader(tc.body))
		if tc.admin {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		}
		h.RecoverIdleTrials(c)
		require.Equal(t, tc.want, w.Code, w.Body.String())
	}
}
