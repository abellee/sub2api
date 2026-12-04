package store

import (
	"context"
	"fmt"
	"strings"
)

type UsageItemMetadata struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	CoverAsset  string `json:"cover_asset"`
	ActiveAsset string `json:"active_asset"`
}

// No inventory, effect parameters, or admin-only fields are exposed.
func (s *Store) UsageItemMetadata(ctx context.Context, ids []int64) ([]UsageItemMetadata, error) {
	items := make([]UsageItemMetadata, 0)
	if len(ids) == 0 {
		return items, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,cover_asset,active_asset FROM items WHERE id IN (`+strings.Join(placeholders, ",")+`) ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item UsageItemMetadata
		if err := rows.Scan(&item.ID, &item.Name, &item.CoverAsset, &item.ActiveAsset); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
