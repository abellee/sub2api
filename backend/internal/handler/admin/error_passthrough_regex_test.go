package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type regexRuleRepository struct {
	service.ErrorPassthroughRepository
	rule   *model.ErrorPassthroughRule
	writes int
}

func (r *regexRuleRepository) List(context.Context) ([]*model.ErrorPassthroughRule, error) {
	if r.rule == nil {
		return nil, nil
	}
	return []*model.ErrorPassthroughRule{r.rule}, nil
}
func (r *regexRuleRepository) GetByID(context.Context, int64) (*model.ErrorPassthroughRule, error) {
	return r.rule, nil
}
func (r *regexRuleRepository) Create(_ context.Context, rule *model.ErrorPassthroughRule) (*model.ErrorPassthroughRule, error) {
	rule.ID = 1
	r.rule = rule
	r.writes++
	return rule, nil
}
func (r *regexRuleRepository) Update(ctx context.Context, rule *model.ErrorPassthroughRule) (*model.ErrorPassthroughRule, error) {
	return r.Create(ctx, rule)
}

func TestErrorPassthroughRegexAPI(t *testing.T) {
	repo := &regexRuleRepository{}
	h := NewErrorPassthroughHandler(service.NewErrorPassthroughService(repo, nil))
	router := gin.New()
	router.POST("/rules", h.Create)
	router.PUT("/rules/:id", h.Update)
	request := func(method, path, body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
	}
	request("POST", "/rules", `{"name":"bad","regex_patterns":["["]}`, http.StatusBadRequest)
	require.Zero(t, repo.writes)
	request("POST", "/rules", `{"name":"domains","regex_patterns":["(?i)example\\.com"]}`, http.StatusOK)
	require.Equal(t, []string{`(?i)example\.com`}, repo.rule.RegexPatterns)
	request("PUT", "/rules/1", `{"enabled":false}`, http.StatusOK)
	require.Equal(t, []string{`(?i)example\.com`}, repo.rule.RegexPatterns)
	request("PUT", "/rules/1", `{"regex_patterns":["("]}`, http.StatusBadRequest)
	require.Equal(t, []string{`(?i)example\.com`}, repo.rule.RegexPatterns)
	request("PUT", "/rules/1", `{"keywords":["balance"],"regex_patterns":[]}`, http.StatusOK)
	require.Empty(t, repo.rule.RegexPatterns)
	request("PUT", "/rules/1", `{"keywords":[],"regex_patterns":[]}`, http.StatusBadRequest)
}
