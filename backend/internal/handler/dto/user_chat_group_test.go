package dto

import (
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestUserChatGroupProfileAdminOnly(t *testing.T) {
	at := time.Now().UTC()
	user := &service.User{ID: 2, ChatGroupUserID: "00123", ChatGroupJoinedAt: &at, ChatGroupLeftAt: &at, ChatGroupBoundAt: &at}
	admin := UserFromServiceAdmin(user)
	require.Equal(t, "00123", admin.ChatGroupUserID)
	require.Equal(t, &at, admin.ChatGroupJoinedAt)
	require.Equal(t, &at, admin.ChatGroupLeftAt)
	require.Equal(t, &at, admin.ChatGroupBoundAt)
	raw, err := json.Marshal(UserFromService(user))
	require.NoError(t, err)
	require.NotContains(t, string(raw), "chat_group_")
}
