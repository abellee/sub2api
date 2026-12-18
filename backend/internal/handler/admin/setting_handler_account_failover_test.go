package admin

import (
	"context"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSettingsAccountFailoverSwitchPersistsAndPreservesOmission(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	require.False(t, h.settingService.IsAccountErrorFailoverEnabled(context.Background()))
	for _, enabled := range []bool{true, false} {
		rec := doUpdateSettings(t, h, map[string]any{"account_error_failover_enabled": enabled}, nil)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.Equal(t, enabled, h.settingService.IsAccountErrorFailoverEnabled(context.Background()))
		want := "false"
		if enabled {
			want = "true"
		}
		require.Equal(t, want, repo.values[service.SettingKeyAccountErrorFailoverEnabled])
		require.Contains(t, rec.Body.String(), `"account_error_failover_enabled":`+want)
		rec = doUpdateSettings(t, h, map[string]any{"site_name": "preserve"}, nil)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.Equal(t, want, repo.values[service.SettingKeyAccountErrorFailoverEnabled])
		require.Equal(t, enabled, h.settingService.IsAccountErrorFailoverEnabled(context.Background()))

		get := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(get)
		c.Request = httptest.NewRequest("GET", "/api/v1/admin/settings", nil)
		h.GetSettings(c)
		require.Equal(t, 200, get.Code, get.Body.String())
		require.Contains(t, get.Body.String(), `"account_error_failover_enabled":`+want)
	}
}

func TestSettingsConversationFailoverTimeoutSwitchLimit(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	const key = service.SettingKeyAccountErrorFailoverTimeoutSwitchLimit
	for _, value := range []int{3, 0} {
		rec := doUpdateSettings(t, h, map[string]any{key: value}, nil)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"`+key+`":`+strconv.Itoa(value))
		rec = doUpdateSettings(t, h, map[string]any{"site_name": "preserve"}, nil)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.Equal(t, strconv.Itoa(value), repo.values[key])
	}
	for _, invalid := range []any{-1, 1.5} {
		rec := doUpdateSettings(t, h, map[string]any{key: invalid}, nil)
		require.Equal(t, 400, rec.Code)
		require.Equal(t, "0", repo.values[key])
	}
}

func TestSettingsConversationFailoverTimeoutPersists(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	rec := doUpdateSettings(t, h, map[string]any{"account_error_failover_enabled": true, "account_error_failover_timeout_seconds": 5}, nil)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Equal(t, "5", repo.values[service.SettingKeyAccountErrorFailoverTimeoutSeconds])
	require.Contains(t, rec.Body.String(), "\"account_error_failover_timeout_seconds\":5")
	rec = doUpdateSettings(t, h, map[string]any{"site_name": "preserve"}, nil)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Equal(t, "5", repo.values[service.SettingKeyAccountErrorFailoverTimeoutSeconds])
	settings, err := h.settingService.GetAllSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, 5, settings.AccountErrorFailoverTimeoutSeconds)
	for _, timeout := range []int{0, -1, 3601} {
		rec := doUpdateSettings(t, h, map[string]any{"account_error_failover_timeout_seconds": timeout}, nil)
		require.Equal(t, 400, rec.Code, rec.Body.String())
		require.Equal(t, "5", repo.values[service.SettingKeyAccountErrorFailoverTimeoutSeconds])
	}
}
