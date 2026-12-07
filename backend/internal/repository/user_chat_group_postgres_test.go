package repository

import (
	"context"
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
	"time"
)

func TestChatGroupUserPostgresRoundTripAndClear(t *testing.T) {
	dsn := os.Getenv("CHAT_GROUP_TEST_DSN")
	if dsn == "" {
		t.Skip("set CHAT_GROUP_TEST_DSN to a disposable chat_group_test_ database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	var name string
	require.NoError(t, db.QueryRow("SELECT current_database()").Scan(&name))
	require.Contains(t, name, "chat_group_test_")
	ctx := context.Background()
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	defer client.Close()
	repo := newUserRepositoryWithSQL(client, db)
	at := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	user := &service.User{Email: "group@example.test", PasswordHash: "hash", Role: service.RoleUser, Status: service.StatusActive, ChatGroupUserID: "001234567890123456789", ChatGroupJoinedAt: &at, ChatGroupLeftAt: &at, ChatGroupBoundAt: &at}
	require.NoError(t, repo.Create(ctx, user))
	stored, err := repo.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, user.ChatGroupUserID, stored.ChatGroupUserID)
	require.True(t, at.Equal(*stored.ChatGroupJoinedAt))
	require.True(t, at.Equal(*stored.ChatGroupBoundAt))
	stale := *stored
	_, err = db.Exec("UPDATE users SET username='concurrent', balance=12.5 WHERE id=$1", user.ID)
	require.NoError(t, err)
	stale.ChatGroupLeftAt = nil
	require.NoError(t, repo.Update(ctx, &stale, service.UserUpdateFields{ChatGroupLeftAt: true}))
	stored, err = repo.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Nil(t, stored.ChatGroupLeftAt)
	require.True(t, at.Equal(*stored.ChatGroupJoinedAt))
	require.True(t, at.Equal(*stored.ChatGroupBoundAt))
	require.Equal(t, "concurrent", stored.Username)
	require.Equal(t, 12.5, stored.Balance)
	stale.ChatGroupUserID = "changed"
	stale.ChatGroupLeftAt = &at
	require.NoError(t, repo.Update(ctx, &stale, service.UserUpdateFields{ChatGroupUserID: true}))
	stored, err = repo.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Nil(t, stored.ChatGroupLeftAt)
	require.Equal(t, "changed", stored.ChatGroupUserID)
}
