//go:build unit

package admin

import (
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"net/http"
	"strings"
	"testing"
)

func TestChatGroupSettingRoundTripAndPartialUpdate(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	rec := doUpdateSettings(t, h, map[string]any{"chat_group_id": " 001234567890123456789 "}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "001234567890123456789", repo.values[service.SettingKeyChatGroupID])
	require.Contains(t, rec.Body.String(), `"chat_group_id":"001234567890123456789"`)
	rec = doUpdateSettings(t, h, map[string]any{"site_name": "Keep group"}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "001234567890123456789", repo.values[service.SettingKeyChatGroupID])
	rec = doUpdateSettings(t, h, map[string]any{"chat_group_id": strings.Repeat("x", 256)}, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	rec = doUpdateSettings(t, h, map[string]any{"chat_group_id": ""}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, repo.values[service.SettingKeyChatGroupID])
}

func TestChatGroupTimeUpdateDistinguishesOmittedNullAndValue(t *testing.T) {
	var req UpdateUserRequest
	require.NoError(t, json.Unmarshal([]byte(`{"chat_group_left_at":null}`), &req))
	require.True(t, req.ChatGroupLeftAt.Set)
	require.Nil(t, req.ChatGroupLeftAt.Value)
	require.False(t, req.ChatGroupJoinedAt.Set)
	require.False(t, req.ChatGroupBoundAt.Set)
	require.NoError(t, json.Unmarshal([]byte(`{"chat_group_bound_at":"2026-12-08T01:02:03Z"}`), &req))
	require.True(t, req.ChatGroupBoundAt.Set)
	require.Equal(t, 2026, req.ChatGroupBoundAt.Value.Year())
	require.Error(t, json.Unmarshal([]byte(`{"chat_group_left_at":"invalid"}`), &req))
}
