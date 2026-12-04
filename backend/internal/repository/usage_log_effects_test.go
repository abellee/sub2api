package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageEffectRecordingIsIdempotentAndCannotChangeBilling(t *testing.T) {
	for _, scenario := range []string{"recorded", "replayed", "conflicting result", "wrong owner", "cost not settled"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			repo := &usageLogRepository{db: db, sql: db}
			receipt := &service.UsageEffectWrite{UserID: 2, APIKeyID: 3, RequestID: "request", UsageEffect: service.UsageEffect{EffectID: "event/rule", EventID: "event", Kind: "points", Value: "10"}}
			mock.ExpectBegin()
			query := mock.ExpectQuery("SELECT id, actual_cost::text FROM usage_logs").WithArgs(int64(2), int64(3), "request")
			if scenario == "wrong owner" {
				query.WillReturnRows(sqlmock.NewRows([]string{"id", "actual_cost"}))
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"id", "actual_cost"}).AddRow(7, "0.10000000"))
			}
			switch scenario {
			case "wrong owner":
				mock.ExpectRollback()
				require.ErrorIs(t, repo.RecordEffect(context.Background(), receipt), service.ErrUsageLogNotFound)
			case "cost not settled":
				before, after := "0.10000000", "0.08000000"
				receipt.Kind, receipt.ItemID, receipt.Value, receipt.CostBefore, receipt.CostAfter = "cost", 5, "8折", &before, &after
				mock.ExpectRollback()
				require.ErrorIs(t, repo.RecordEffect(context.Background(), receipt), service.ErrUsageEffectConflict)
			case "conflicting result":
				mock.ExpectQuery("INSERT INTO usage_log_effects").WillReturnError(sql.ErrNoRows)
				mock.ExpectRollback()
				require.ErrorIs(t, repo.RecordEffect(context.Background(), receipt), service.ErrUsageEffectConflict)
			default:
				mock.ExpectQuery("INSERT INTO usage_log_effects").WillReturnRows(sqlmock.NewRows([]string{"effect_id"}).AddRow("event/rule"))
				mock.ExpectCommit()
				require.NoError(t, repo.RecordEffect(context.Background(), receipt))
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestUsageEffectsLoadOneBatchWithoutCrossRecordLeakage(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	repo := &usageLogRepository{sql: db}
	logs := []service.UsageLog{{ID: 2}, {ID: 3}}
	mock.ExpectQuery("SELECT usage_log_id,payload FROM usage_log_effects").WithArgs("{2,3}").
		WillReturnRows(sqlmock.NewRows([]string{"usage_log_id", "payload"}).
			AddRow(3, []byte(`{"effect_id":"second","kind":"item","item_id":7,"value":"1"}`)).
			AddRow(2, []byte(`{"effect_id":"first","kind":"points","value":"10"}`)))
	require.NoError(t, repo.loadUsageLogEffects(context.Background(), logs))
	require.Equal(t, "first", logs[0].Effects[0].EffectID)
	require.Equal(t, int64(7), logs[1].Effects[0].ItemID)
	require.NoError(t, repo.loadUsageLogEffects(context.Background(), nil))
	require.NoError(t, mock.ExpectationsWereMet())
}
