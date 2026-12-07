package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrChatGroupBindingCodeInvalid = infraerrors.BadRequest("CHAT_GROUP_BINDING_CODE_INVALID", "绑定码无效或已使用，请重新复制")
	ErrChatGroupMemberConflict     = infraerrors.Conflict("CHAT_GROUP_MEMBER_CONFLICT", "成员标识已属于其他用户或存在重复记录")
)

type ChatGroupRepository interface {
	GetChatGroupBindingCode(context.Context, int64, string, bool) (string, error)
	BindChatGroup(context.Context, int64, string, string, string, time.Time) (*User, bool, error)
	LeaveChatGroup(context.Context, string, time.Time) (*User, bool, error)
	SetChatGroupBinding(context.Context, int64, bool, time.Time) (*User, bool, error)
}

func (s *UserService) chatGroupRepository() (ChatGroupRepository, error) {
	repo, ok := s.userRepo.(ChatGroupRepository)
	if !ok {
		return nil, fmt.Errorf("chat group repository is not configured")
	}
	return repo, nil
}

func (s *UserService) GetChatGroupBindingCode(ctx context.Context, userID int64, reset bool) (string, error) {
	repo, err := s.chatGroupRepository()
	if err != nil {
		return "", err
	}
	var token [32]byte
	if _, err = rand.Read(token[:]); err != nil {
		return "", err
	}
	return repo.GetChatGroupBindingCode(ctx, userID, base64.RawURLEncoding.EncodeToString(token[:]), reset)
}

func validateQQMember(memberID, nickname string) error {
	if memberID == "" || len(memberID) > 255 {
		return infraerrors.BadRequest("INVALID_CHAT_GROUP_MEMBER_ID", "成员标识不能为空，且不能超过 255 字节")
	}
	if len(nickname) > 255 {
		return infraerrors.BadRequest("QQ_NICKNAME_TOO_LONG", "QQ 昵称不能超过 255 字节")
	}
	return nil
}

// BindQQGroup accepts membership confirmed by an authenticated group bot.
func (s *UserService) BindQQGroup(ctx context.Context, email, groupID, memberID, nickname string) (*User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	groupID, memberID = strings.TrimSpace(groupID), strings.TrimSpace(memberID)
	nickname = strings.TrimSpace(nickname)
	if len(nickname) > 255 {
		return nil, infraerrors.BadRequest("QQ_NICKNAME_TOO_LONG", "QQ 昵称不能超过 255 字节")
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || !strings.HasSuffix(email, "@qq.com") || len(email) > 254 {
		return nil, infraerrors.BadRequest("INVALID_QQ_EMAIL", "请提供有效的 QQ 邮箱")
	}
	if groupID == "" || memberID == "" || len(groupID) > 255 || len(memberID) > 255 {
		return nil, infraerrors.BadRequest("INVALID_CHAT_GROUP_ID", "群标识和成员标识不能为空，且不能超过 255 字节")
	}
	configured, err := s.settingRepo.GetValue(ctx, SettingKeyChatGroupID)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, fmt.Errorf("load chat group setting: %w", err)
	}
	if strings.TrimSpace(configured) == "" || groupID != strings.TrimSpace(configured) {
		return nil, infraerrors.Forbidden("CHAT_GROUP_MISMATCH", "群标识不匹配或尚未配置")
	}
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	return s.bindQQMember(ctx, user.ID, "", groupID, memberID, nickname)
}

func (s *UserService) BindQQGroupByCode(ctx context.Context, code, memberID, nickname string) (*User, error) {
	code, memberID, nickname = strings.TrimSpace(code), strings.TrimSpace(memberID), strings.TrimSpace(nickname)
	if err := validateQQMember(memberID, nickname); err != nil {
		return nil, err
	}
	if len(code) != 43 {
		return nil, ErrChatGroupBindingCodeInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil || len(decoded) != 32 {
		return nil, ErrChatGroupBindingCodeInvalid
	}
	groupID, err := s.settingRepo.GetValue(ctx, SettingKeyChatGroupID)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, err
	}
	return s.bindQQMember(ctx, 0, code, strings.TrimSpace(groupID), memberID, nickname)
}

func (s *UserService) bindQQMember(ctx context.Context, userID int64, code, groupID, memberID, nickname string) (*User, error) {
	repo, err := s.chatGroupRepository()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	user, joined, err := repo.BindChatGroup(ctx, userID, code, memberID, nickname, now)
	if err != nil {
		return nil, err
	}
	if joined {
		publishGameplay(ctx, "user.chat_group_joined", user.ID, fmt.Sprintf("%d:%s", user.ID, rand.Text()),
			"chat_group_id", groupID, "chat_group_user_id", memberID, "joined_at", now, "bound_at", now)
	}
	return user, nil
}

func (s *UserService) LeaveQQGroup(ctx context.Context, memberID string) (*User, error) {
	memberID = strings.TrimSpace(memberID)
	if err := validateQQMember(memberID, ""); err != nil {
		return nil, err
	}
	repo, err := s.chatGroupRepository()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	user, changed, err := repo.LeaveChatGroup(ctx, memberID, now)
	if err != nil {
		return nil, err
	}
	if changed {
		publishGameplay(ctx, "user.chat_group_left", user.ID, fmt.Sprintf("%d:%s", user.ID, rand.Text()), "chat_group_user_id", memberID, "left_at", now)
	}
	return user, nil
}

func (s *UserService) SetQQGroupBinding(ctx context.Context, userID int64, bound bool) (*User, error) {
	repo, err := s.chatGroupRepository()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	user, changed, err := repo.SetChatGroupBinding(ctx, userID, bound, now)
	if err != nil {
		return nil, err
	}
	if changed {
		reference := fmt.Sprintf("%d:%s", user.ID, rand.Text())
		if bound {
			publishGameplay(ctx, "user.chat_group_joined", user.ID, reference, "chat_group_user_id", user.ChatGroupUserID, "joined_at", now, "bound_at", now)
		} else {
			publishGameplay(ctx, "user.chat_group_left", user.ID, reference, "left_at", now)
		}
	}
	return user, nil
}
