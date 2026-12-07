package repository

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestQQGroupBindingCodePostgresFlowAndConcurrency(t *testing.T) {
	dsn := os.Getenv("CHAT_GROUP_TEST_DSN")
	if dsn == "" {
		t.Skip("set CHAT_GROUP_TEST_DSN to a disposable chat_group_test_ database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	var database string
	require.NoError(t, db.QueryRow("SELECT current_database()").Scan(&database))
	require.Contains(t, database, "chat_group_test_")
	ctx := context.Background()
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	defer client.Close()
	repo := newUserRepositoryWithSQL(client, db)
	user := &service.User{Email: "qq-flow@example.test", Notes: "old note", PasswordHash: "hash", Role: service.RoleUser, Status: service.StatusActive}
	require.NoError(t, repo.Create(ctx, user))
	svc := service.NewUserService(repo, NewSettingRepository(client), nil, nil)
	code, err := svc.GetChatGroupBindingCode(ctx, user.ID, false)
	require.NoError(t, err)
	require.Len(t, code, 43)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := svc.GetChatGroupBindingCode(ctx, user.ID, false)
			require.NoError(t, err)
			require.Equal(t, code, got)
		}()
	}
	wg.Wait()
	newCode, err := svc.GetChatGroupBindingCode(ctx, user.ID, true)
	require.NoError(t, err)
	require.NotEqual(t, code, newCode)
	_, err = svc.BindQQGroupByCode(ctx, code, "000-member", "nickname")
	require.ErrorIs(t, err, service.ErrChatGroupBindingCodeInvalid)
	_, err = db.Exec(`UPDATE users SET balance=12.5,username='preserve-name' WHERE id=$1`, user.ID)
	require.NoError(t, err)
	bound, err := svc.BindQQGroupByCode(ctx, newCode, "000-member", "  nickname  ")
	require.NoError(t, err)
	require.Equal(t, "nickname", bound.Notes)
	require.Equal(t, "preserve-name", bound.Username)
	require.Equal(t, 12.5, bound.Balance)
	require.Nil(t, bound.ChatGroupLeftAt)
	require.Equal(t, bound.ChatGroupJoinedAt, bound.ChatGroupBoundAt)
	_, err = svc.BindQQGroupByCode(ctx, newCode, "hijack", "")
	require.ErrorIs(t, err, service.ErrChatGroupBindingCodeInvalid)
	left, err := svc.LeaveQQGroup(ctx, "000-member")
	require.NoError(t, err)
	require.NotNil(t, left.ChatGroupLeftAt)
	require.Equal(t, bound.ChatGroupBoundAt, left.ChatGroupBoundAt)
	code, err = svc.GetChatGroupBindingCode(ctx, user.ID, false)
	require.NoError(t, err)
	rejoined, err := svc.BindQQGroupByCode(ctx, code, "000-member", "")
	require.NoError(t, err)
	require.Nil(t, rejoined.ChatGroupLeftAt)
	require.Equal(t, "nickname", rejoined.Notes)
	_, err = svc.LeaveQQGroup(ctx, "unknown-member")
	require.ErrorIs(t, err, service.ErrUserNotFound)

	other := &service.User{Email: "qq-other@example.test", PasswordHash: "hash", Role: service.RoleUser, Status: service.StatusActive}
	require.NoError(t, repo.Create(ctx, other))
	otherCode, err := svc.GetChatGroupBindingCode(ctx, other.ID, false)
	require.NoError(t, err)
	// A forced random collision must fail at the database boundary, never reuse a code.
	_, err = repo.GetChatGroupBindingCode(ctx, user.ID, otherCode, true)
	require.Error(t, err)
	unchanged, err := svc.GetChatGroupBindingCode(ctx, other.ID, false)
	require.NoError(t, err)
	require.Equal(t, otherCode, unchanged)
	_, err = svc.BindQQGroupByCode(ctx, otherCode, "000-member", "")
	require.ErrorIs(t, err, service.ErrChatGroupMemberConflict)
	// The conflict rolls code consumption back, so the original code is still usable.
	_, err = svc.BindQQGroupByCode(ctx, otherCode, "other-member", "")
	require.NoError(t, err)

	code, err = svc.GetChatGroupBindingCode(ctx, user.ID, false)
	require.NoError(t, err)
	results := make(chan error, 2)
	for _, member := range []string{"racer-one", "racer-two"} {
		wg.Add(1)
		go func(member string) {
			defer wg.Done()
			_, err := svc.BindQQGroupByCode(ctx, code, member, "")
			results <- err
		}(member)
	}
	wg.Wait()
	close(results)
	success, invalid := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, service.ErrChatGroupBindingCodeInvalid)
			invalid++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, invalid)

	// Manual changes work without a member ID and invalidate all outstanding codes.
	code, err = svc.GetChatGroupBindingCode(ctx, user.ID, false)
	require.NoError(t, err)
	unbound, err := svc.SetQQGroupBinding(ctx, user.ID, false)
	require.NoError(t, err)
	require.Empty(t, unbound.ChatGroupUserID)
	require.Nil(t, unbound.ChatGroupBoundAt)
	require.NotNil(t, unbound.ChatGroupLeftAt)
	require.NotNil(t, unbound.ChatGroupJoinedAt)
	_, err = svc.BindQQGroupByCode(ctx, code, "stale-code", "")
	require.ErrorIs(t, err, service.ErrChatGroupBindingCodeInvalid)
	beforeJoined := unbound.ChatGroupJoinedAt
	manual, err := svc.SetQQGroupBinding(ctx, user.ID, true)
	require.NoError(t, err)
	require.Empty(t, manual.ChatGroupUserID)
	require.Nil(t, manual.ChatGroupLeftAt)
	require.Equal(t, manual.ChatGroupJoinedAt, manual.ChatGroupBoundAt)
	require.False(t, manual.ChatGroupJoinedAt.Before(*beforeJoined))
	require.Equal(t, "nickname", manual.Notes)
	require.Equal(t, 12.5, manual.Balance)
	again, err := svc.SetQQGroupBinding(ctx, user.ID, true)
	require.NoError(t, err)
	require.Equal(t, manual.ChatGroupBoundAt, again.ChatGroupBoundAt)
	_, err = svc.SetQQGroupBinding(ctx, 9223372036854775807, true)
	require.ErrorIs(t, err, service.ErrUserNotFound)

	// Legacy duplicates must not mark several users as having left.
	_, err = db.Exec(`UPDATE users SET chat_group_user_id='legacy-duplicate',chat_group_left_at=NULL WHERE id IN ($1,$2)`, user.ID, other.ID)
	require.NoError(t, err)
	_, err = svc.LeaveQQGroup(ctx, "legacy-duplicate")
	require.ErrorIs(t, err, service.ErrChatGroupMemberConflict)
	var changed int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM users WHERE id IN ($1,$2) AND chat_group_left_at IS NOT NULL`, user.ID, other.ID).Scan(&changed))
	require.Zero(t, changed)
	_, err = svc.BindQQGroupByCode(ctx, strings.Repeat("x", 43), "member", "")
	require.Error(t, err)
}
