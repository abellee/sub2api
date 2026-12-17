package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserAnnouncementPreviewAndDetailJSON(t *testing.T) {
	item := &service.UserAnnouncement{Announcement: service.Announcement{
		ID: 1, Title: "公告", CoverURL: "/cover.png", Summary: "摘要", IsPinned: true, Icon: "📌",
	}}
	preview, err := json.Marshal(UserAnnouncementFromService(item))
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(preview, &fields))
	require.NotContains(t, fields, "content")
	require.Equal(t, "/cover.png", fields["cover_url"])
	require.Equal(t, "摘要", fields["summary"])
	require.Equal(t, true, fields["is_pinned"])
	require.Equal(t, "📌", fields["icon"])

	item.Announcement.Content = "# 正文"
	detail, err := json.Marshal(UserAnnouncementFromService(item))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(detail, &fields))
	require.Equal(t, "# 正文", fields["content"])
}
