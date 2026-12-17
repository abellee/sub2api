package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type announcementRepoStub struct {
	item   *Announcement
	active []Announcement
}

func (s *announcementRepoStub) Create(_ context.Context, a *Announcement) error {
	s.item = a
	return nil
}

func (s *announcementRepoStub) GetByID(_ context.Context, _ int64) (*Announcement, error) {
	if s.item == nil {
		return nil, ErrAnnouncementNotFound
	}
	return s.item, nil
}

func (s *announcementRepoStub) GetVisibilityByID(ctx context.Context, id int64) (*Announcement, error) {
	return s.GetByID(ctx, id)
}

func (s *announcementRepoStub) Update(_ context.Context, a *Announcement) error {
	s.item = a
	return nil
}

func (*announcementRepoStub) Delete(context.Context, int64) error {
	return nil
}

func (*announcementRepoStub) List(context.Context, pagination.PaginationParams, AnnouncementListFilters) ([]Announcement, *pagination.PaginationResult, error) {
	return nil, nil, nil
}

func (s *announcementRepoStub) ListActive(context.Context, time.Time) ([]Announcement, error) {
	return s.active, nil
}

func TestAnnouncementServiceCreateRejectsEqualStartEndTimes(t *testing.T) {
	repo := &announcementRepoStub{}
	svc := NewAnnouncementService(repo, nil, nil, nil, nil)
	now := time.Unix(1776790020, 0)

	_, err := svc.Create(context.Background(), &CreateAnnouncementInput{
		Title:      "公告",
		Content:    "内容",
		Status:     AnnouncementStatusActive,
		NotifyMode: AnnouncementNotifyModePopup,
		StartsAt:   &now,
		EndsAt:     &now,
	})
	require.ErrorIs(t, err, ErrAnnouncementInvalidSchedule)
}

func TestAnnouncementServiceUpdateRejectsEqualStartEndTimes(t *testing.T) {
	repo := &announcementRepoStub{
		item: &Announcement{
			ID:         1,
			Title:      "公告",
			Content:    "内容",
			Status:     AnnouncementStatusActive,
			NotifyMode: AnnouncementNotifyModePopup,
		},
	}
	svc := NewAnnouncementService(repo, nil, nil, nil, nil)
	now := time.Unix(1776790020, 0)
	startsAt := &now
	endsAt := &now

	_, err := svc.Update(context.Background(), 1, &UpdateAnnouncementInput{
		StartsAt: &startsAt,
		EndsAt:   &endsAt,
	})
	require.ErrorIs(t, err, ErrAnnouncementInvalidSchedule)
}

func TestAnnouncementServiceSavesPreviewAndOptionalPinnedIcon(t *testing.T) {
	ctx := context.Background()
	repo := &announcementRepoStub{}
	svc := NewAnnouncementService(repo, nil, nil, nil, nil)
	_, err := svc.Create(ctx, &CreateAnnouncementInput{
		Title: "公告", Content: "![首图](https://example.com/a.png) **更新说明**", IsPinned: true, Icon: "📢",
	})
	require.NoError(t, err)
	require.Equal(t, "https://example.com/a.png", repo.item.CoverURL)
	require.Equal(t, "更新说明", repo.item.Summary)
	require.True(t, repo.item.IsPinned)
	require.Equal(t, "📢", repo.item.Icon)

	content := "# 修订版"
	_, err = svc.Update(ctx, 1, &UpdateAnnouncementInput{Content: &content})
	require.NoError(t, err)
	require.Empty(t, repo.item.CoverURL)
	require.Equal(t, "修订版", repo.item.Summary)
	require.Equal(t, "📢", repo.item.Icon)

	unpin := false
	_, err = svc.Update(ctx, 1, &UpdateAnnouncementInput{IsPinned: &unpin})
	require.NoError(t, err)
	require.False(t, repo.item.IsPinned)
	require.Equal(t, "📢", repo.item.Icon)
	require.Equal(t, "修订版", repo.item.Summary)

	_, err = svc.Create(ctx, &CreateAnnouncementInput{Title: "公告", Content: "正文", IsPinned: true})
	require.NoError(t, err)
	require.Empty(t, repo.item.Icon)
	_, err = svc.Create(ctx, &CreateAnnouncementInput{Title: "公告", Content: "正文", IsPinned: true, Icon: "arbitrary text"})
	require.ErrorIs(t, err, ErrAnnouncementInvalidIcon)
}

func TestAnnouncementIconWithoutPin(t *testing.T) {
	ctx := context.Background()
	repo := &announcementRepoStub{}
	svc := NewAnnouncementService(repo, nil, nil, nil, nil)
	_, err := svc.Create(ctx, &CreateAnnouncementInput{Title: "公告", Content: "正文", Icon: "✨"})
	require.NoError(t, err)
	require.Equal(t, "✨", repo.item.Icon)
	require.False(t, repo.item.IsPinned)
	icon := "bad"
	_, err = svc.Update(ctx, 1, &UpdateAnnouncementInput{Icon: &icon})
	require.ErrorIs(t, err, ErrAnnouncementInvalidIcon)
	icon = "🚀"
	_, err = svc.Update(ctx, 1, &UpdateAnnouncementInput{Icon: &icon})
	require.NoError(t, err)
	require.Equal(t, icon, repo.item.Icon)
	icon = ""
	_, err = svc.Update(ctx, 1, &UpdateAnnouncementInput{Icon: &icon})
	require.NoError(t, err)
	require.Empty(t, repo.item.Icon)
}

type announcementReadsStub struct {
	AnnouncementReadRepository
	reads map[int64]time.Time
}

func (r announcementReadsStub) GetReadMapByUser(context.Context, int64, []int64) (map[int64]time.Time, error) {
	return r.reads, nil
}

func TestAnnouncementServiceUserListAndDetail(t *testing.T) {
	ctx := context.Background()
	newest := Announcement{ID: 1, Status: AnnouncementStatusActive, CreatedAt: time.Now()}
	older := Announcement{ID: 2, Status: AnnouncementStatusActive, IsPinned: true}
	hidden := Announcement{ID: 3, Status: AnnouncementStatusActive, Targeting: AnnouncementTargeting{
		AnyOf: []AnnouncementConditionGroup{{AllOf: []AnnouncementCondition{
			{Type: AnnouncementConditionTypeBalance, Operator: AnnouncementOperatorGT, Value: 100},
		}}},
	}}
	repo := &announcementRepoStub{active: []Announcement{newest, hidden, older}}
	reads := announcementReadsStub{reads: map[int64]time.Time{1: time.Now()}}
	svc := NewAnnouncementService(repo, reads, reactionUserRepo{}, reactionSubRepo{}, nil)
	items, err := svc.ListForUser(ctx, 2, false)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, newest.ID, items[0].Announcement.ID)
	require.NotNil(t, items[0].ReadAt)
	require.Equal(t, older.ID, items[1].Announcement.ID)
	require.Nil(t, items[1].ReadAt)
	unread, err := svc.ListForUser(ctx, 2, true)
	require.NoError(t, err)
	require.Equal(t, items[1:], unread)

	newest.Content = "正文"
	repo.item = &newest
	detail, err := svc.GetForUser(ctx, 2, newest.ID)
	require.NoError(t, err)
	require.Equal(t, "正文", detail.Announcement.Content)
	require.Equal(t, items[0].ReadAt, detail.ReadAt)
	expired := time.Now().Add(-time.Hour)
	for _, item := range []Announcement{hidden, {Status: AnnouncementStatusDraft}, {Status: AnnouncementStatusActive, EndsAt: &expired}} {
		repo.item = &item
		_, err = svc.GetForUser(ctx, 2, 3)
		require.ErrorIs(t, err, ErrAnnouncementNotFound)
	}
}
