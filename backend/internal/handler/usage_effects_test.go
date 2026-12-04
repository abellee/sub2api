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

type usageEffectWriterStub struct {
	service.UsageLogRepository
	receipt *service.UsageEffectWrite
}

func (s *usageEffectWriterStub) RecordEffect(_ context.Context, receipt *service.UsageEffectWrite) error {
	s.receipt = receipt
	return nil
}

func TestUsageEffectReceiptRecordsExactIdentifiers(t *testing.T) {
	repo := &usageEffectWriterStub{}
	h := &UsageHandler{usageService: service.NewUsageService(repo, nil, nil, nil)}
	r := gin.New()
	r.POST("/effects", h.RecordEffect("internal-secret"))
	req := httptest.NewRequest(http.MethodPost, "/effects", strings.NewReader(`{"user_id":2,"api_key_id":3,"request_id":"client:req","effect_id":"event/rule","event_id":"event","kind":"points","value":"10"}`))
	req.Header.Set("X-Internal-Token", "internal-secret")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, int64(2), repo.receipt.UserID)
	require.Equal(t, "client:req", repo.receipt.RequestID)
	require.Equal(t, "10", repo.receipt.Value)
}

func TestUsageEffectReceiptRequiresInternalAuthentication(t *testing.T) {
	for _, expected := range []string{"", "internal-secret"} {
		for _, supplied := range []string{"", "user-jwt", "wrong-secret"} {
			r := gin.New()
			r.POST("/effects", (&UsageHandler{}).RecordEffect(expected))
			request := httptest.NewRequest(http.MethodPost, "/effects", strings.NewReader(`{}`))
			request.Header.Set("X-Internal-Token", supplied)
			request.Header.Set("Authorization", "Bearer admin-jwt")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, request)
			require.Equal(t, http.StatusUnauthorized, w.Code)
		}
	}
}

func TestUsageEffectReceiptRejectsArbitraryFieldUpdates(t *testing.T) {
	for _, body := range []string{`{"table":"users","balance":100}`, `{} {}`, strings.Repeat("x", 64*1024+1)} {
		r := gin.New()
		r.POST("/effects", (&UsageHandler{}).RecordEffect("internal-secret"))
		request := httptest.NewRequest(http.MethodPost, "/effects", strings.NewReader(body))
		request.Header.Set("X-Internal-Token", "internal-secret")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, request)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
}
