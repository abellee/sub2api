package repository

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOAuthIPv6Accounts(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := newAccountRepositoryWithSQL(nil, db, nil)
	pool := `{"strategy":"shared","cidr":"2001:db8::/64"}`
	mock.ExpectQuery(`SELECT id, type, COALESCE.*proxy_id IS NULL AND status IN \('active','error'\) THEN extra->'openai_ipv6_pool'.*deleted_at IS NULL AND platform='openai' AND type IN \('oauth','apikey'\)`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "type", "fixed", "pool"}).
			AddRow(2, "apikey", "", []byte(pool)).
			AddRow(3, "oauth", "2001:db8::1", nil).
			AddRow(4, "oauth", "", []byte(`{"strategy":"session"}`)))
	rows, err := repo.OAuthIPv6Accounts(t.Context())
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.Equal(t, service.AccountTypeAPIKey, rows[0].Type)
	require.Equal(t, service.AccountTypeOAuth, rows[1].Type)
	require.JSONEq(t, pool, string(rows[0].Pool))
	require.Equal(t, "2001:db8::1", rows[1].Fixed)
	require.Empty(t, rows[1].Pool)
	require.JSONEq(t, `{"strategy":"session"}`, string(rows[2].Pool))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOAuthIPv6SchedulerExtra(t *testing.T) {
	extra := map[string]any{service.OpenAIIPv6PoolKey: map[string]any{"strategy": "key", "cidr": "2001:db8::/64"}}
	require.Equal(t, extra, filterSchedulerExtra(extra))
}

func TestOAuthIPv6HTTPIsolation(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		cfg := &config.Config{}
		cfg.Gateway.OpenAIHTTP2.Enabled = h2
		svc := NewHTTPUpstream(cfg).(*httpUpstreamService)
		get := func(ip string) *upstreamClientEntry {
			entry, err := svc.getClientEntryForSource("", 2, 1, service.HTTPUpstreamProfileOpenAI, false, true, ip)
			require.NoError(t, err)
			return entry
		}
		a := get("2001:db8::1")
		require.Same(t, a, get("2001:db8::1"))
		require.NotSame(t, a, get("2001:db8::2"))
		require.NotSame(t, a, get(""))
	}
}
