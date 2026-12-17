package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/announcementpreview"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

type AnnouncementService struct {
	announcementRepo AnnouncementRepository
	readRepo         AnnouncementReadRepository
	userRepo         UserRepository
	userSubRepo      UserSubscriptionRepository
	reactionRepo     AnnouncementReactionRepository
}

func NewAnnouncementService(
	announcementRepo AnnouncementRepository,
	readRepo AnnouncementReadRepository,
	userRepo UserRepository,
	userSubRepo UserSubscriptionRepository,
	reactionRepo AnnouncementReactionRepository,
) *AnnouncementService {
	return &AnnouncementService{
		announcementRepo: announcementRepo,
		readRepo:         readRepo,
		userRepo:         userRepo,
		userSubRepo:      userSubRepo,
		reactionRepo:     reactionRepo,
	}
}

type CreateAnnouncementInput struct {
	Title      string
	Content    string
	IsPinned   bool
	Icon       string
	Status     string
	NotifyMode string
	Targeting  AnnouncementTargeting
	StartsAt   *time.Time
	EndsAt     *time.Time
	ActorID    *int64 // 管理员用户ID
}

type UpdateAnnouncementInput struct {
	Title      *string
	Content    *string
	IsPinned   *bool
	Icon       *string
	Status     *string
	NotifyMode *string
	Targeting  *AnnouncementTargeting
	StartsAt   **time.Time
	EndsAt     **time.Time
	ActorID    *int64 // 管理员用户ID
}

type UserAnnouncement struct {
	Announcement Announcement
	ReadAt       *time.Time
}

type AnnouncementUserReadStatus struct {
	UserID   int64      `json:"user_id"`
	Email    string     `json:"email"`
	Username string     `json:"username"`
	Balance  float64    `json:"balance"`
	Eligible bool       `json:"eligible"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
}

func (s *AnnouncementService) Create(ctx context.Context, input *CreateAnnouncementInput) (*Announcement, error) {
	if input == nil {
		return nil, ErrAnnouncementNilInput
	}

	if !isJSONTimeInRange(input.StartsAt) || !isJSONTimeInRange(input.EndsAt) {
		return nil, ErrAnnouncementInvalidSchedule
	}

	title := strings.TrimSpace(input.Title)
	content := strings.TrimSpace(input.Content)
	if title == "" || len(title) > 200 {
		return nil, ErrAnnouncementInvalidTitle
	}
	if content == "" {
		return nil, ErrAnnouncementContentRequired
	}

	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = AnnouncementStatusDraft
	}
	if !isValidAnnouncementStatus(status) {
		return nil, ErrAnnouncementInvalidStatus
	}

	targeting, err := domain.AnnouncementTargeting(input.Targeting).NormalizeAndValidate()
	if err != nil {
		return nil, err
	}

	notifyMode := strings.TrimSpace(input.NotifyMode)
	if notifyMode == "" {
		notifyMode = AnnouncementNotifyModeSilent
	}
	if !isValidAnnouncementNotifyMode(notifyMode) {
		return nil, ErrAnnouncementInvalidNotifyMode
	}

	if input.StartsAt != nil && input.EndsAt != nil {
		if !input.StartsAt.Before(*input.EndsAt) {
			return nil, ErrAnnouncementInvalidSchedule
		}
	}

	icon, err := announcementIcon(input.IsPinned, input.Icon)
	if err != nil {
		return nil, err
	}
	coverURL, summary := announcementpreview.Extract(content)
	a := &Announcement{
		Title:      title,
		Content:    content,
		CoverURL:   coverURL,
		Summary:    summary,
		IsPinned:   input.IsPinned,
		Icon:       icon,
		Status:     status,
		NotifyMode: notifyMode,
		Targeting:  targeting,
		StartsAt:   input.StartsAt,
		EndsAt:     input.EndsAt,
	}
	if input.ActorID != nil && *input.ActorID > 0 {
		a.CreatedBy = input.ActorID
		a.UpdatedBy = input.ActorID
	}

	if err := s.announcementRepo.Create(ctx, a); err != nil {
		return nil, fmt.Errorf("create announcement: %w", err)
	}
	return a, nil
}

func (s *AnnouncementService) Update(ctx context.Context, id int64, input *UpdateAnnouncementInput) (*Announcement, error) {
	if input == nil {
		return nil, ErrAnnouncementNilInput
	}

	if (input.StartsAt != nil && !isJSONTimeInRange(*input.StartsAt)) ||
		(input.EndsAt != nil && !isJSONTimeInRange(*input.EndsAt)) {
		return nil, ErrAnnouncementInvalidSchedule
	}

	a, err := s.announcementRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if title == "" || len(title) > 200 {
			return nil, ErrAnnouncementInvalidTitle
		}
		a.Title = title
	}
	if input.Content != nil {
		content := strings.TrimSpace(*input.Content)
		if content == "" {
			return nil, ErrAnnouncementContentRequired
		}
		if content != a.Content {
			a.Content = content
			a.CoverURL, a.Summary = announcementpreview.Extract(content)
		}
	}
	if input.IsPinned != nil {
		a.IsPinned = *input.IsPinned
	}
	if input.Icon != nil {
		a.Icon = *input.Icon
	}
	a.Icon, err = announcementIcon(a.IsPinned, a.Icon)
	if err != nil {
		return nil, err
	}
	if input.Status != nil {
		status := strings.TrimSpace(*input.Status)
		if !isValidAnnouncementStatus(status) {
			return nil, ErrAnnouncementInvalidStatus
		}
		a.Status = status
	}

	if input.NotifyMode != nil {
		notifyMode := strings.TrimSpace(*input.NotifyMode)
		if !isValidAnnouncementNotifyMode(notifyMode) {
			return nil, ErrAnnouncementInvalidNotifyMode
		}
		a.NotifyMode = notifyMode
	}

	if input.Targeting != nil {
		targeting, err := domain.AnnouncementTargeting(*input.Targeting).NormalizeAndValidate()
		if err != nil {
			return nil, err
		}
		a.Targeting = targeting
	}

	if input.StartsAt != nil {
		a.StartsAt = *input.StartsAt
	}
	if input.EndsAt != nil {
		a.EndsAt = *input.EndsAt
	}

	if a.StartsAt != nil && a.EndsAt != nil {
		if !a.StartsAt.Before(*a.EndsAt) {
			return nil, ErrAnnouncementInvalidSchedule
		}
	}

	if input.ActorID != nil && *input.ActorID > 0 {
		a.UpdatedBy = input.ActorID
	}

	if err := s.announcementRepo.Update(ctx, a); err != nil {
		return nil, fmt.Errorf("update announcement: %w", err)
	}
	return a, nil
}

func (s *AnnouncementService) Delete(ctx context.Context, id int64) error {
	if err := s.announcementRepo.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete announcement: %w", err)
	}
	return nil
}

func (s *AnnouncementService) GetByID(ctx context.Context, id int64) (*Announcement, error) {
	return s.announcementRepo.GetByID(ctx, id)
}

func (s *AnnouncementService) List(ctx context.Context, params pagination.PaginationParams, filters AnnouncementListFilters) ([]Announcement, *pagination.PaginationResult, error) {
	return s.announcementRepo.List(ctx, params, filters)
}

func (s *AnnouncementService) userAudience(ctx context.Context, userID int64) (float64, map[int64]struct{}, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return 0, nil, fmt.Errorf("get user: %w", err)
	}
	activeSubs, err := s.userSubRepo.ListActiveByUserID(ctx, userID)
	if err != nil {
		return 0, nil, fmt.Errorf("list active subscriptions: %w", err)
	}
	groupIDs := make(map[int64]struct{}, len(activeSubs))
	for i := range activeSubs {
		groupIDs[activeSubs[i].GroupID] = struct{}{}
	}
	return user.Balance, groupIDs, nil
}

func (s *AnnouncementService) ListForUser(ctx context.Context, userID int64, unreadOnly bool) ([]UserAnnouncement, error) {
	anns, err := s.announcementRepo.ListActive(ctx, time.Now())
	if err != nil {
		return nil, fmt.Errorf("list active announcements: %w", err)
	}
	if len(anns) == 0 {
		return []UserAnnouncement{}, nil
	}

	balance, groupIDs, err := s.userAudience(ctx, userID)
	if err != nil {
		return nil, err
	}

	// 查询已按发布时间倒序排列，筛选时保留顺序，置顶和已读状态均不影响排序。
	visible := make([]UserAnnouncement, 0, len(anns))
	ids := make([]int64, 0, len(anns))
	for i := range anns {
		if anns[i].Targeting.Matches(balance, groupIDs) {
			visible = append(visible, UserAnnouncement{Announcement: anns[i]})
			ids = append(ids, anns[i].ID)
		}
	}
	if len(visible) == 0 {
		return visible, nil
	}

	readMap, err := s.readRepo.GetReadMapByUser(ctx, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("get read map: %w", err)
	}
	out := visible[:0]
	for _, item := range visible {
		if readAt, ok := readMap[item.Announcement.ID]; ok {
			if unreadOnly {
				continue
			}
			item.ReadAt = &readAt
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *AnnouncementService) GetForUser(ctx context.Context, userID, announcementID int64) (*UserAnnouncement, error) {
	a, err := s.announcementRepo.GetByID(ctx, announcementID)
	if err != nil {
		return nil, err
	}
	if err := s.requireVisible(ctx, userID, a); err != nil {
		return nil, err
	}

	readMap, err := s.readRepo.GetReadMapByUser(ctx, userID, []int64{announcementID})
	if err != nil {
		return nil, fmt.Errorf("get read map: %w", err)
	}
	item := &UserAnnouncement{Announcement: *a}
	if readAt, ok := readMap[a.ID]; ok {
		item.ReadAt = &readAt
	}
	return item, nil
}

func (s *AnnouncementService) MarkRead(ctx context.Context, userID, announcementID int64) error {
	if err := s.checkVisibleToUser(ctx, userID, announcementID); err != nil {
		return err
	}
	if err := s.readRepo.MarkRead(ctx, announcementID, userID, time.Now()); err != nil {
		return fmt.Errorf("mark read: %w", err)
	}
	publishGameplay(ctx, "announcement.read", userID, gameplayValue(userID)+":"+gameplayValue(announcementID), "source_id", announcementID)
	return nil
}

func (s *AnnouncementService) checkVisibleToUser(ctx context.Context, userID, announcementID int64) error {
	a, err := s.announcementRepo.GetVisibilityByID(ctx, announcementID)
	if err != nil {
		return err
	}
	return s.requireVisible(ctx, userID, a)
}

func (s *AnnouncementService) requireVisible(ctx context.Context, userID int64, a *Announcement) error {
	if !a.IsActiveAt(time.Now()) {
		return ErrAnnouncementNotFound
	}
	balance, groupIDs, err := s.userAudience(ctx, userID)
	if err != nil {
		return err
	}
	if !a.Targeting.Matches(balance, groupIDs) {
		return ErrAnnouncementNotFound
	}
	return nil
}

func (s *AnnouncementService) ListUserReadStatus(
	ctx context.Context,
	announcementID int64,
	params pagination.PaginationParams,
	search string,
	readOnly bool,
) ([]AnnouncementUserReadStatus, *pagination.PaginationResult, int64, error) {
	ann, err := s.announcementRepo.GetByID(ctx, announcementID)
	if err != nil {
		return nil, nil, 0, err
	}

	filters := UserListFilters{
		Search: strings.TrimSpace(search),
	}
	if readOnly {
		filters.ReadAnnouncementID = announcementID
	}
	readCount, err := s.readRepo.CountByAnnouncementID(ctx, announcementID)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("count read users: %w", err)
	}

	users, page, err := s.userRepo.ListWithFilters(ctx, params, filters)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("list users: %w", err)
	}

	userIDs := make([]int64, 0, len(users))
	for i := range users {
		userIDs = append(userIDs, users[i].ID)
	}

	readMap, err := s.readRepo.GetReadMapByUsers(ctx, announcementID, userIDs)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("get read map: %w", err)
	}

	out := make([]AnnouncementUserReadStatus, 0, len(users))
	for i := range users {
		u := users[i]
		subs, err := s.userSubRepo.ListActiveByUserID(ctx, u.ID)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("list active subscriptions: %w", err)
		}
		activeGroupIDs := make(map[int64]struct{}, len(subs))
		for j := range subs {
			activeGroupIDs[subs[j].GroupID] = struct{}{}
		}

		readAt, ok := readMap[u.ID]
		var ptr *time.Time
		if ok {
			t := readAt
			ptr = &t
		}

		out = append(out, AnnouncementUserReadStatus{
			UserID:   u.ID,
			Email:    u.Email,
			Username: u.Username,
			Balance:  u.Balance,
			Eligible: domain.AnnouncementTargeting(ann.Targeting).Matches(u.Balance, activeGroupIDs),
			ReadAt:   ptr,
		})
	}

	return out, page, readCount, nil
}

func announcementIcon(pinned bool, icon string) (string, error) {
	if !pinned {
		return "", nil
	}
	switch icon {
	case "", "📢", "📌", "🔔", "⚠️", "🔥", "✨", "🎉", "🎁", "🚀", "💡", "🛠️", "✅", "💬", "📅", "⭐", "❤️":
		return icon, nil
	default:
		return "", ErrAnnouncementInvalidIcon
	}
}

func isValidAnnouncementStatus(status string) bool {
	switch status {
	case AnnouncementStatusDraft, AnnouncementStatusActive, AnnouncementStatusArchived:
		return true
	default:
		return false
	}
}

func isValidAnnouncementNotifyMode(mode string) bool {
	switch mode {
	case AnnouncementNotifyModeSilent, AnnouncementNotifyModePopup:
		return true
	default:
		return false
	}
}
