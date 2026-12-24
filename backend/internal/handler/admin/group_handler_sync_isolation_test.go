package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupHandlerSyncIsolationRoundTrip(t *testing.T) {
	svc := newStubAdminService()
	r := newSimpleModeGroupRouter(svc)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/groups", strings.NewReader(`{"name":"sync","platform":"openai","sync_isolation_enabled":true,"cache_miss_isolation_enabled":true,"cache_miss_isolation_requests":4,"cache_miss_isolation_input_tokens":1024,"cache_miss_recovery_rate":85.5,"cache_miss_recovery_requests":5}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.True(t, svc.createdGroups[0].SyncIsolationEnabled)
	require.True(t, svc.createdGroups[0].CacheMissIsolationEnabled)
	require.Equal(t, int64(4), svc.createdGroups[0].CacheMissIsolationRequests)
	require.Equal(t, int64(1024), svc.createdGroups[0].CacheMissIsolationInputTokens)
	require.Equal(t, 85.5, *svc.createdGroups[0].CacheMissRecoveryRate)
	require.Equal(t, int64(5), *svc.createdGroups[0].CacheMissRecoveryRequests)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/groups/2", strings.NewReader(`{"sync_isolation_enabled":false,"cache_miss_isolation_enabled":false,"cache_miss_recovery_rate":95,"cache_miss_recovery_requests":6}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, svc.updatedGroups[len(svc.updatedGroups)-1].SyncIsolationEnabled)
	require.False(t, *svc.updatedGroups[len(svc.updatedGroups)-1].SyncIsolationEnabled)
	require.False(t, *svc.updatedGroups[len(svc.updatedGroups)-1].CacheMissIsolationEnabled)
	g := &service.Group{SyncIsolationEnabled: true, SyncIsolationSourceGroupID: 9, CacheMissIsolationEnabled: true, CacheMissRecoveryRate: 95, CacheMissRecoveryRequests: 6}
	require.Equal(t, 95.0, *svc.updatedGroups[len(svc.updatedGroups)-1].CacheMissRecoveryRate)
	require.Equal(t, int64(6), *svc.updatedGroups[len(svc.updatedGroups)-1].CacheMissRecoveryRequests)
	require.Equal(t, 95.0, groupForSimpleMode(g).CacheMissRecoveryRate)
	require.Equal(t, int64(6), dto.GroupFromServiceAdmin(g).CacheMissRecoveryRequests)
	require.True(t, groupForSimpleMode(g).CacheMissIsolationEnabled)
	require.True(t, dto.GroupFromServiceAdmin(g).CacheMissIsolationEnabled)
	require.True(t, dto.GroupFromServiceAdmin(g).SyncIsolationEnabled)
	require.Equal(t, int64(9), dto.GroupFromService(g).SyncIsolationSourceGroupID)
	require.True(t, groupForSimpleMode(g).SyncIsolationEnabled)
}
