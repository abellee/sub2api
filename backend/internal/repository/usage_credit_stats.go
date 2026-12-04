package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func (r *dashboardAggregationRepository) RefreshUsageCreditStats(ctx context.Context) error {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return nil
	}
	for range 24 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		err = func() error {
			defer func() { _ = tx.Rollback() }()
			var hour time.Time
			if err := tx.QueryRowContext(ctx, `SELECT bucket_start FROM usage_credit_dirty_hours ORDER BY bucket_start FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&hour); err != nil {
				return err
			}
			// The row lock retains any concurrent settlement as work for the next cycle.
			if err := newDashboardAggregationRepositoryWithSQL(tx).AggregateRange(ctx, hour, hour.Add(time.Hour)); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM usage_credit_dirty_hours WHERE bucket_start=$1`, hour); err != nil {
				return err
			}
			return tx.Commit()
		}()
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}
