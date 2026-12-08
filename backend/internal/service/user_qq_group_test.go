//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
	"lotteryd/api/events"
)

type qqGroupUserRepo struct {
	UserRepository
	user        *User
	lookupEmail string
	lookupErr   error
	updateErr   error
	fields      UserUpdateFields
	written     *User
	code        string
}

func (r *qqGroupUserRepo) GetByEmail(_ context.Context, email string) (*User, error) {
	r.lookupEmail = email
	if r.lookupErr != nil {
		return nil, r.lookupErr
	}
	user := *r.user
	return &user, nil
}

func (r *qqGroupUserRepo) Update(_ context.Context, user *User, fields UserUpdateFields) error {
	r.fields, r.written = fields, user
	return r.updateErr
}

func (r *qqGroupUserRepo) GetChatGroupBindingCode(_ context.Context, _ int64, candidate string, reset bool) (string, error) {
	if reset || r.code == "" {
		r.code = candidate
	}
	return r.code, nil
}

func (r *qqGroupUserRepo) BindChatGroup(ctx context.Context, _ int64, code, memberID, nickname string, now time.Time) (*User, bool, error) {
	if code != "" && code != r.code {
		return nil, false, ErrChatGroupBindingCodeInvalid
	}
	user := *r.user
	joined := user.ChatGroupBoundAt == nil || user.ChatGroupLeftAt != nil || user.ChatGroupUserID != memberID
	user.ChatGroupUserID, user.ChatGroupJoinedAt, user.ChatGroupBoundAt, user.ChatGroupLeftAt = memberID, &now, &now, nil
	fields := UserUpdateFields{ChatGroupUserID: true, ChatGroupJoinedAt: true, ChatGroupBoundAt: true, ChatGroupLeftAt: true}
	if nickname != "" {
		user.Notes, fields.Notes = nickname, true
	}
	if err := r.Update(ctx, &user, fields); err != nil {
		return nil, false, err
	}
	r.user, r.code = &user, ""
	return &user, joined, nil
}

func (r *qqGroupUserRepo) LeaveChatGroup(_ context.Context, memberID string, now time.Time) (*User, bool, error) {
	if r.user.ChatGroupUserID != memberID {
		return nil, false, ErrUserNotFound
	}
	user := *r.user
	changed := user.ChatGroupLeftAt == nil
	user.ChatGroupLeftAt = &now
	r.user = &user
	return &user, changed, nil
}

func (r *qqGroupUserRepo) SetChatGroupBinding(ctx context.Context, _ int64, bound bool, now time.Time) (*User, bool, error) {
	user := *r.user
	wasBound := user.ChatGroupBoundAt != nil && user.ChatGroupLeftAt == nil
	if bound && !wasBound {
		user.ChatGroupJoinedAt, user.ChatGroupBoundAt, user.ChatGroupLeftAt = &now, &now, nil
	} else if !bound {
		user.ChatGroupUserID, user.ChatGroupBoundAt = "", nil
		if user.ChatGroupLeftAt == nil {
			user.ChatGroupLeftAt = &now
		}
	}
	if err := r.Update(ctx, &user, UserUpdateFields{}); err != nil {
		return nil, false, err
	}
	r.user, r.code = &user, ""
	return &user, wasBound != bound, nil
}

func TestQQGroupManualBindingAndUnbinding(t *testing.T) {
	ctx := context.Background()
	repo := &qqGroupUserRepo{user: &User{ID: 2, Email: "manual@example.test", Notes: "keep", Balance: 12.5}}
	svc := NewUserService(repo, nil, nil, nil)
	var emitted []events.Event
	events.SetSink(func(e events.Event) { emitted = append(emitted, e) })
	defer events.SetSink(nil)
	_, err := svc.GetChatGroupBindingCode(ctx, 2, false)
	require.NoError(t, err)
	bound, err := svc.SetQQGroupBinding(ctx, 2, true)
	require.NoError(t, err)
	require.NotNil(t, bound.ChatGroupBoundAt)
	require.Equal(t, bound.ChatGroupBoundAt, bound.ChatGroupJoinedAt)
	require.Nil(t, bound.ChatGroupLeftAt)
	require.Empty(t, bound.ChatGroupUserID, "manual binding must not invent a QQ member identifier")
	require.Empty(t, repo.code)
	again, err := svc.SetQQGroupBinding(ctx, 2, true)
	require.NoError(t, err)
	require.Equal(t, bound.ChatGroupBoundAt, again.ChatGroupBoundAt)
	require.Len(t, emitted, 1)
	left, err := svc.SetQQGroupBinding(ctx, 2, false)
	require.NoError(t, err)
	require.Nil(t, left.ChatGroupBoundAt)
	require.NotNil(t, left.ChatGroupLeftAt)
	require.Equal(t, bound.ChatGroupJoinedAt, left.ChatGroupJoinedAt)
	require.Equal(t, "keep", left.Notes)
	require.Equal(t, 12.5, left.Balance)
	_, err = svc.SetQQGroupBinding(ctx, 2, false)
	require.NoError(t, err)
	require.Len(t, emitted, 2)
	require.Equal(t, "user.chat_group_joined", emitted[0].Type)
	require.Equal(t, "user.chat_group_left", emitted[1].Type)
	repo.updateErr = errors.New("write failed")
	_, err = svc.SetQQGroupBinding(ctx, 2, true)
	require.Error(t, err)
	require.Len(t, emitted, 2)
}

func TestBindQQGroupUsesCurrentTimeAndOnlyWritesMembership(t *testing.T) {
	ctx := context.Background()
	previous := time.Now().Add(-time.Hour)
	repo := &qqGroupUserRepo{user: &User{ID: 2, Email: "user2@qq.com", Balance: 12.5, ChatGroupJoinedAt: &previous, ChatGroupBoundAt: &previous}}
	settings := &settingRepoStub{values: map[string]string{SettingKeyChatGroupID: "001234567890123456789"}}
	svc := NewUserService(repo, settings, nil, nil)
	before := time.Now().UTC()
	user, err := svc.BindQQGroup(ctx, " User2@QQ.COM ", " 001234567890123456789 ", " 009876543210987654321 ", "")
	require.NoError(t, err)
	require.Equal(t, "user2@qq.com", repo.lookupEmail)
	require.Equal(t, "009876543210987654321", user.ChatGroupUserID)
	require.Equal(t, user.ChatGroupJoinedAt, user.ChatGroupBoundAt)
	require.False(t, user.ChatGroupBoundAt.Before(before))
	require.False(t, user.ChatGroupBoundAt.After(time.Now().UTC()))
	require.Equal(t, UserUpdateFields{ChatGroupUserID: true, ChatGroupJoinedAt: true, ChatGroupBoundAt: true, ChatGroupLeftAt: true}, repo.fields)
	require.Equal(t, 12.5, repo.written.Balance)
}

func TestBindQQGroupAcceptsAnyEmailDomain(t *testing.T) {
	for _, email := range []string{"user2@qq.com", "user2@gmail.com", "user2@163.com", "user2@example.test"} {
		t.Run(email, func(t *testing.T) {
			repo := &qqGroupUserRepo{user: &User{ID: 2, Email: email}}
			settings := &settingRepoStub{values: map[string]string{SettingKeyChatGroupID: "group"}}
			svc := NewUserService(repo, settings, nil, nil)
			user, err := svc.BindQQGroup(context.Background(), " "+strings.ToUpper(email)+" ", "group", "member", "")
			require.NoError(t, err)
			require.Equal(t, email, repo.lookupEmail)
			require.Equal(t, email, user.Email)
			require.Equal(t, "member", user.ChatGroupUserID)
			require.NotNil(t, repo.written)
		})
	}
}

func TestBindQQGroupRejectsInvalidInputsAndNeverWritesOnFailure(t *testing.T) {
	var emitted []events.Event
	events.SetSink(func(e events.Event) { emitted = append(emitted, e) })
	defer events.SetSink(nil)
	for _, tc := range []struct {
		name, email, groupID, memberID, configured string
		settingErr, lookupErr, updateErr           error
		status                                     int
	}{
		{name: "wrong group", email: "user2@qq.com", groupID: "other", memberID: "member", configured: "expected", status: 403},
		{name: "unset group", email: "user2@qq.com", groupID: "group", memberID: "member", status: 403},
		{name: "missing setting", email: "user2@qq.com", groupID: "group", memberID: "member", settingErr: ErrSettingNotFound, status: 403},
		{name: "setting failure", email: "user2@qq.com", groupID: "group", memberID: "member", settingErr: errors.New("database unavailable"), status: 500},
		{name: "blank email", email: " ", groupID: "group", memberID: "member", status: 400},
		{name: "missing domain", email: "user2", groupID: "group", memberID: "member", status: 400},
		{name: "long email", email: strings.Repeat("a", 243) + "@example.test", groupID: "group", memberID: "member", status: 400},
		{name: "not an email", email: "@qq.com", groupID: "group", memberID: "member", status: 400},
		{name: "display name", email: "User <user2@qq.com>", groupID: "group", memberID: "member", status: 400},
		{name: "blank member", email: "user2@qq.com", groupID: "group", memberID: " ", status: 400},
		{name: "long member", email: "user2@qq.com", groupID: "group", memberID: strings.Repeat("中", 86), status: 400},
		{name: "blank group", email: "user2@qq.com", groupID: " ", memberID: "member", status: 400},
		{name: "unknown user", email: "user2@qq.com", groupID: "group", memberID: "member", configured: "group", lookupErr: ErrUserNotFound, status: 404},
		{name: "write failure", email: "user2@qq.com", groupID: "group", memberID: "member", configured: "group", updateErr: errors.New("write failed"), status: 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &qqGroupUserRepo{user: &User{ID: 2}, lookupErr: tc.lookupErr, updateErr: tc.updateErr}
			settings := &settingRepoStub{values: map[string]string{SettingKeyChatGroupID: tc.configured}, err: tc.settingErr}
			user, err := NewUserService(repo, settings, nil, nil).BindQQGroup(context.Background(), tc.email, tc.groupID, tc.memberID, "")
			require.Error(t, err)
			require.Nil(t, user)
			status, _ := infraerrors.ToHTTP(err)
			require.Equal(t, tc.status, status)
			if tc.updateErr == nil {
				require.Nil(t, repo.written)
			}
			if tc.status == 403 {
				require.Empty(t, repo.lookupEmail, "group must be checked before looking up a user")
			}
		})
	}
	require.Empty(t, emitted, "failed binding must never emit an entry event")
}

func TestBindQQGroupOptionalNicknameAndEntryEvent(t *testing.T) {
	var emitted []events.Event
	events.SetSink(func(e events.Event) { emitted = append(emitted, e) })
	defer events.SetSink(nil)
	for _, nickname := range []string{"", "  ", "  QQ昵称  "} {
		repo := &qqGroupUserRepo{user: &User{ID: 2, Email: "user2@qq.com", Notes: "existing note"}}
		settings := &settingRepoStub{values: map[string]string{SettingKeyChatGroupID: "group"}}
		svc := NewUserService(repo, settings, nil, nil)
		user, err := svc.BindQQGroup(context.Background(), "user2@qq.com", "group", "member", nickname)
		require.NoError(t, err)
		if strings.TrimSpace(nickname) == "" {
			require.Equal(t, "existing note", user.Notes)
			require.False(t, repo.fields.Notes)
		} else {
			require.Equal(t, "QQ昵称", user.Notes)
			require.True(t, repo.fields.Notes)
		}
		require.Len(t, emitted, 1)
		require.Equal(t, "user.chat_group_joined", emitted[0].Type)
		require.EqualValues(t, 2, emitted[0].UserID)
		require.Equal(t, "group", emitted[0].Data["chat_group_id"])
		require.Equal(t, "member", emitted[0].Data["chat_group_user_id"])
		require.Equal(t, emitted[0].Data["joined_at"], emitted[0].Data["bound_at"])
		require.NotContains(t, emitted[0].Data, "qq_nickname")
		_, err = svc.BindQQGroup(context.Background(), "user2@qq.com", "group", "member", "updated nickname")
		require.NoError(t, err)
		require.Len(t, emitted, 1, "bot retries must not emit another entry event")
		_, err = svc.BindQQGroup(context.Background(), "user2@qq.com", "group", "different-member", "")
		require.NoError(t, err)
		require.Len(t, emitted, 2)
		require.NotEqual(t, emitted[0].Reference, emitted[1].Reference)
		emitted = nil
	}
	_, err := NewUserService(nil, nil, nil, nil).BindQQGroup(context.Background(), "user2@qq.com", "group", "member", strings.Repeat("中", 86))
	require.Error(t, err)
	require.Empty(t, emitted)
}

func TestQQGroupCodeResetConsumptionLeaveAndRejoin(t *testing.T) {
	ctx := context.Background()
	repo := &qqGroupUserRepo{user: &User{ID: 2, Email: "user2@example.test", Notes: "old"}}
	svc := NewUserService(repo, &settingRepoStub{values: map[string]string{SettingKeyChatGroupID: "group"}}, nil, nil)
	var emitted []events.Event
	events.SetSink(func(e events.Event) { emitted = append(emitted, e) })
	defer events.SetSink(nil)
	code, err := svc.GetChatGroupBindingCode(ctx, 2, false)
	require.NoError(t, err)
	require.Len(t, code, 43)
	again, err := svc.GetChatGroupBindingCode(ctx, 2, false)
	require.NoError(t, err)
	require.Equal(t, code, again)
	fresh, err := svc.GetChatGroupBindingCode(ctx, 2, true)
	require.NoError(t, err)
	require.NotEqual(t, code, fresh)
	_, err = svc.BindQQGroupByCode(ctx, code, "member", "")
	require.ErrorIs(t, err, ErrChatGroupBindingCodeInvalid)
	require.Empty(t, emitted)
	user, err := svc.BindQQGroupByCode(ctx, fresh, "member", "nickname")
	require.NoError(t, err)
	require.Equal(t, "nickname", user.Notes)
	require.Nil(t, user.ChatGroupLeftAt)
	require.Len(t, emitted, 1)
	_, err = svc.BindQQGroupByCode(ctx, fresh, "member", "")
	require.ErrorIs(t, err, ErrChatGroupBindingCodeInvalid)
	user, err = svc.LeaveQQGroup(ctx, "member")
	require.NoError(t, err)
	require.NotNil(t, user.ChatGroupLeftAt)
	require.Len(t, emitted, 2)
	require.Equal(t, "user.chat_group_left", emitted[1].Type)
	_, err = svc.LeaveQQGroup(ctx, "member")
	require.NoError(t, err)
	require.Len(t, emitted, 2)
	fresh, err = svc.GetChatGroupBindingCode(ctx, 2, false)
	require.NoError(t, err)
	user, err = svc.BindQQGroupByCode(ctx, fresh, "member", "")
	require.NoError(t, err)
	require.Nil(t, user.ChatGroupLeftAt)
	require.Len(t, emitted, 3)
	require.NotEqual(t, emitted[0].Reference, emitted[2].Reference)
}
