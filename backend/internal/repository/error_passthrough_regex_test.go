//go:build unit

package repository

import (
	"context"
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestErrorPassthroughRegexRepositoryRoundTrip(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE error_passthrough_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT, created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL,
		name TEXT NOT NULL, enabled BOOLEAN NOT NULL, priority INTEGER NOT NULL,
		error_codes JSON, keywords JSON, regex_patterns JSON, match_mode TEXT NOT NULL, platforms JSON,
		passthrough_code BOOLEAN NOT NULL, response_code INTEGER, passthrough_body BOOLEAN NOT NULL,
		custom_message TEXT, skip_monitoring BOOLEAN NOT NULL, description TEXT)`)
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	repo := NewErrorPassthroughRepository(client)
	ctx := context.Background()
	patterns := []string{`(?i)\brelay\.example\.com\b`, `\buser@example\.com\b`}
	created, err := repo.Create(ctx, &model.ErrorPassthroughRule{
		Name: "hide domains", Enabled: true, MatchMode: model.MatchModeAny,
		RegexPatterns: patterns, PassthroughCode: true, PassthroughBody: true,
	})
	require.NoError(t, err)
	require.Equal(t, patterns, created.RegexPatterns)
	loaded, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, patterns, loaded.RegexPatterns)
	loaded.RegexPatterns = []string{`\bbalance\b`}
	_, err = repo.Update(ctx, loaded)
	require.NoError(t, err)
	listed, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, []string{`\bbalance\b`}, listed[0].RegexPatterns)
	loaded.RegexPatterns = []string{}
	_, err = repo.Update(ctx, loaded)
	require.NoError(t, err)
	loaded, err = repo.GetByID(ctx, loaded.ID)
	require.NoError(t, err)
	require.NotNil(t, loaded.RegexPatterns)
	require.Empty(t, loaded.RegexPatterns)
}
