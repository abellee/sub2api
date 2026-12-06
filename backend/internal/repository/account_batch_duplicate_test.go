package repository

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBatchDuplicateAccountsRepositoryCommitsOrRollsBackTogether(t *testing.T) {
	for _, failSecond := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "rollback"}[failSecond], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			repo := newAccountRepositoryWithSQL(client, nil, nil)
			accounts := []*service.Account{
				{Name: "source-1", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Credentials: map[string]any{"api_key": "secret"}},
				{Name: "source-2", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Credentials: map[string]any{"api_key": "secret"}},
			}
			mock.ExpectBegin()
			for i := range accounts {
				mock.ExpectQuery(`INSERT INTO "accounts"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(42 + i)))
				outbox := mock.ExpectExec(`INSERT INTO scheduler_outbox`)
				if failSecond && i == 1 {
					outbox.WillReturnError(errors.New("outbox failed"))
				} else {
					outbox.WillReturnResult(sqlmock.NewResult(1, 1))
				}
			}
			if failSecond {
				mock.ExpectRollback()
			} else {
				mock.ExpectCommit()
			}
			err = repo.CreateManyWithAccountGroups(context.Background(), 0, accounts)
			if failSecond {
				require.ErrorContains(t, err, "outbox failed")
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestDuplicateAccountInheritsCostRulesAtomically(t *testing.T) {
	for _, failCost := range []bool{false, true} {
		t.Run(map[bool]string{false: "inherits", true: "rolls_back"}[failCost], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			repo := newAccountRepositoryWithSQL(client, nil, nil)
			rate := 1.0
			account := &service.Account{Name: "copy", Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Status: service.StatusActive, RateMultiplier: &rate, Extra: map[string]any{service.UpstreamBillingRateSyncEnabledExtraKey: true}}
			mock.ExpectBegin()
			mock.ExpectQuery(`INSERT INTO "accounts"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(42)))
			inherit := mock.ExpectExec(`UPDATE channel_account_stats_pricing_rules`).WithArgs(int64(1336), int64(42))
			if failCost {
				inherit.WillReturnError(errors.New("cost rule update failed"))
				mock.ExpectRollback()
			} else {
				inherit.WillReturnResult(sqlmock.NewResult(0, 2))
				mock.ExpectExec(`UPDATE "accounts"`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery(`SELECT .* FROM "accounts"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(42)))
				mock.ExpectExec(`INSERT INTO scheduler_outbox`).WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}
			err = repo.CreateWithAccountGroups(context.Background(), 1336, account, nil)
			if failCost {
				require.ErrorContains(t, err, "cost rule update failed")
			} else {
				require.NoError(t, err)
				require.Equal(t, false, account.Extra[service.UpstreamBillingRateSyncEnabledExtraKey])
				require.Equal(t, 1.0, *account.RateMultiplier)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
