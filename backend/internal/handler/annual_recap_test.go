package handler

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAnnualRecap(t *testing.T) {
	root := t.TempDir()
	get := func(auth bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/usage/recap/2026?user_id=100", nil)
		if auth {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		}
		AnnualRecap(root)(c)
		require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		return w
	}
	require.Equal(t, 401, get(false).Code)
	require.Contains(t, get(true).Body.String(), "pending")
	v := "abcdef0123456789abcdef0123456789"
	require.NoError(t, os.Mkdir(filepath.Join(root, v), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "current"), []byte(v), 0600))
	require.Contains(t, get(true).Body.String(), "empty")
	file := filepath.Join(root, v, "2.json")
	require.NoError(t, os.WriteFile(file, []byte("{\"state\":\"ready\",\"calls\":42}"), 0600))
	require.JSONEq(t, "{\"code\":0,\"message\":\"success\",\"data\":{\"state\":\"ready\",\"calls\":42}}", get(true).Body.String())
	require.NoError(t, os.WriteFile(file, []byte("{"), 0600))
	require.Equal(t, 503, get(true).Code)
}

func TestAnnualRecapPrompt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "recap-2026-seen")
	claim := func(auth bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/usage/recap/2026/prompt", nil)
		if auth {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		}
		ClaimAnnualRecapPrompt(dir)(c)
		return w
	}
	require.Equal(t, 401, claim(false).Code)
	results := make(chan *httptest.ResponseRecorder, 8)
	for range cap(results) {
		go func() { results <- claim(true) }()
	}
	first := 0
	for range cap(results) {
		r := <-results
		require.Equal(t, 200, r.Code)
		if strings.Contains(r.Body.String(), `"show":true`) {
			first++
		}
	}
	require.Equal(t, 1, first)
	require.Contains(t, claim(true).Body.String(), `"show":false`)
}

type recapAffiliateRepo struct {
	service.AffiliateRepository
	id int64
}

func (repo *recapAffiliateRepo) EnsureUserAffiliate(_ context.Context, id int64) (*service.AffiliateSummary, error) {
	repo.id = id
	return &service.AffiliateSummary{UserID: id, AffCode: "RECAP2"}, nil
}

func TestAnnualRecapInvite(t *testing.T) {
	repo := &recapAffiliateRepo{}
	h := UserHandler{affiliateService: service.NewAffiliateService(repo, nil, nil, nil)}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/usage/recap/2026/invite?user_id=0", nil)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	h.AnnualRecapInvite(c)
	require.EqualValues(t, 2, repo.id)
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"aff_code":"RECAP2"}}`, w.Body.String())
}
