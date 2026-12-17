package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAnnouncementListOrder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		params pagination.PaginationParams
		wantBy string
		want   string
	}{
		{
			name:   "default created_at desc",
			params: pagination.PaginationParams{},
			wantBy: "created_at",
			want:   "desc",
		},
		{
			name: "title asc",
			params: pagination.PaginationParams{
				SortBy:    "title",
				SortOrder: "ASC",
			},
			wantBy: "title",
			want:   "asc",
		},
		{
			name: "status desc",
			params: pagination.PaginationParams{
				SortBy:    "status",
				SortOrder: "desc",
			},
			wantBy: "status",
			want:   "desc",
		},
		{
			name: "invalid falls back",
			params: pagination.PaginationParams{
				SortBy:    "sideways",
				SortOrder: "wat",
			},
			wantBy: "created_at",
			want:   "desc",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotBy, gotOrder := announcementListOrder(tt.params)
			if gotBy != tt.wantBy || gotOrder != tt.want {
				t.Fatalf("announcementListOrder(%+v) = (%q, %q), want (%q, %q)", tt.params, gotBy, gotOrder, tt.wantBy, tt.want)
			}
		})
	}
}

func TestAnnouncementListActivePreviewsAndVisibilityOmitContent(t *testing.T) {
	_, client := newUserEntRepo(t)
	ctx := context.Background()
	repo := NewAnnouncementRepository(client)
	now := time.Now().UTC().Truncate(time.Second)
	create := func(at time.Time) int64 {
		a, err := client.Announcement.Create().
			SetStatus(service.AnnouncementStatusActive).SetCreatedAt(at).
			SetTitle("公告").SetContent("正文").SetSummary("摘要").
			SetCoverURL("https://example.com/a.png").SetIsPinned(true).SetIcon("✨").Save(ctx)
		require.NoError(t, err)
		return a.ID
	}
	first := create(now)
	second := create(now)
	for range 199 {
		create(now.Add(-time.Hour))
	}
	items, err := repo.ListActive(ctx, now)
	require.NoError(t, err)
	require.Len(t, items, 201)
	require.Equal(t, second, items[0].ID)
	require.Equal(t, first, items[1].ID)
	require.Empty(t, items[0].Content)
	require.Equal(t, "摘要", items[0].Summary)
	require.Equal(t, "https://example.com/a.png", items[0].CoverURL)
	require.True(t, items[0].IsPinned)
	require.Equal(t, "✨", items[0].Icon)

	visibility, err := repo.GetVisibilityByID(ctx, first)
	require.NoError(t, err)
	require.Empty(t, visibility.Content)
	require.True(t, visibility.IsActiveAt(now))
	full, err := repo.GetByID(ctx, first)
	require.NoError(t, err)
	require.Equal(t, "正文", full.Content)
}

func TestAnnouncementListFiltersPinnedBeforePagination(t *testing.T) {
	_, client := newUserEntRepo(t)
	ctx := context.Background()
	repo := NewAnnouncementRepository(client)
	for _, entry := range []struct {
		title, status string
		pinned        bool
	}{
		{"维护一", "draft", true},
		{"维护二", "active", true},
		{"维护三", "active", false},
		{"其他", "archived", true},
	} {
		_, err := client.Announcement.Create().SetTitle(entry.title).SetContent("正文").
			SetStatus(entry.status).SetIsPinned(entry.pinned).SetIcon("🎁").Save(ctx)
		require.NoError(t, err)
	}
	params := pagination.PaginationParams{Page: 2, PageSize: 1}
	items, page, err := repo.List(ctx, params, service.AnnouncementListFilters{PinnedOnly: true, Search: "维护"})
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total)
	require.Len(t, items, 1)
	require.Equal(t, "维护一", items[0].Title)
	require.True(t, items[0].IsPinned)
}
