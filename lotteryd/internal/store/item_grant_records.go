package store

import (
	"context"
	"time"
)

type ItemGrantRecord struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	Notes     string    `json:"notes"`
	ItemID    int64     `json:"item_id"`
	Name      string    `json:"name"`
	Quantity  int       `json:"quantity"`
	CreatedAt time.Time `json:"created_at"`
}

type ItemGrantRecordPage struct {
	Items    []ItemGrantRecord `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// A config filter follows the same scheduled run as the admin stock display.
func (s *Store) ListItemGrantRecords(ctx context.Context, page int, configID int64) (ItemGrantRecordPage, error) {
	out := ItemGrantRecordPage{Items: []ItemGrantRecord{}, Page: page, PageSize: 20}
	from := ` FROM item_grants g JOIN items i ON i.id=g.item_id`
	args := []any{}
	if configID > 0 {
		from += ` WHERE EXISTS(SELECT 1 FROM airdrop_configs c JOIN LATERAL (` + currentAirdropRunSQL + `) r ON true JOIN airdrop_claims x ON x.run_id=r.id WHERE c.id=$1 AND NOT c.deleted AND (x.result->>'won')::boolean AND (x.result->>'grant_id')::bigint=g.id)`
		args = append(args, configID)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*)`+from, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	// The only dynamic SQL is a fixed pagination placeholder chosen by the filter.
	pagination := ` LIMIT 20 OFFSET $1`
	if configID > 0 {
		pagination = ` LIMIT 20 OFFSET $2`
	}
	args = append(args, (page-1)*20)
	rows, err := s.db.QueryContext(ctx, `SELECT g.id,g.user_id,g.item_id,i.name,g.quantity,g.created_at`+from+` ORDER BY g.created_at DESC,g.id DESC`+pagination, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var record ItemGrantRecord
		if err = rows.Scan(&record.ID, &record.UserID, &record.ItemID, &record.Name, &record.Quantity, &record.CreatedAt); err != nil {
			return out, err
		}
		out.Items = append(out.Items, record)
	}
	return out, rows.Err()
}
