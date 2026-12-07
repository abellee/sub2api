//go:build unit

package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

type chatGroupUserRepo struct {
	*userRepoStub
	fields UserUpdateFields
}

func (r *chatGroupUserRepo) Update(ctx context.Context, user *User, fields UserUpdateFields) error {
	r.fields = fields
	return r.userRepoStub.Update(ctx, user, fields)
}

func TestAdminUserChatGroupProfile(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	repo := &chatGroupUserRepo{userRepoStub: &userRepoStub{nextID: 2}}
	svc := &adminServiceImpl{userRepo: repo, redeemCodeRepo: &redeemRepoStub{}}
	user, err := svc.CreateUser(context.Background(), &CreateUserInput{Email: "group@example.test", Password: "strong-pass", ChatGroupUserID: " 001234567890123456789 ", ChatGroupJoinedAt: &at, ChatGroupLeftAt: &at, ChatGroupBoundAt: &at})
	require.NoError(t, err)
	require.Equal(t, "001234567890123456789", user.ChatGroupUserID)
	name := "new name"
	user, err = svc.UpdateUser(context.Background(), 2, &UpdateUserInput{Username: &name})
	require.NoError(t, err)
	require.Equal(t, &at, user.ChatGroupLeftAt)
	require.False(t, repo.fields.ChatGroupLeftAt)
	user, err = svc.UpdateUser(context.Background(), 2, &UpdateUserInput{ChatGroupLeftAt: NullableTimeUpdate{Set: true}})
	require.NoError(t, err)
	require.Nil(t, user.ChatGroupLeftAt)
	require.Equal(t, &at, user.ChatGroupJoinedAt)
	require.Equal(t, &at, user.ChatGroupBoundAt)
	require.Equal(t, UserUpdateFields{ChatGroupLeftAt: true}, repo.fields)
	user, err = svc.UpdateUser(context.Background(), 2, &UpdateUserInput{ChatGroupLeftAt: NullableTimeUpdate{Set: true, Value: &at}})
	require.NoError(t, err)
	require.Equal(t, &at, user.ChatGroupLeftAt)
	tooLong := strings.Repeat("x", 256)
	_, err = svc.UpdateUser(context.Background(), 2, &UpdateUserInput{ChatGroupUserID: &tooLong})
	require.Error(t, err)
}
