package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupMapperExposesTemperatureCompatOnlyToAdmins(t *testing.T) {
	group := &service.Group{ID: 14, Platform: service.PlatformAnthropic, AnthropicTemperatureCompat: service.GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}}
	userJSON, err := json.Marshal(GroupFromService(group))
	require.NoError(t, err)
	require.NotContains(t, string(userJSON), "anthropic_temperature_compat")
	adminJSON, err := json.Marshal(GroupFromServiceAdmin(group))
	require.NoError(t, err)
	require.Contains(t, string(adminJSON), `"anthropic_temperature_compat":{"enabled":true,"temperature":1}`)
}
