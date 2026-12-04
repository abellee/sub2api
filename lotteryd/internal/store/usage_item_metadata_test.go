package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store/storetest"
)

func TestUsageItemMetadataDoesNotExposeInventoryOrEffectRules(t *testing.T) {
	s := storetest.Open(t)
	tx, err := s.Begin()
	require.NoError(t, err)
	var id int64
	err = tx.QueryRow(`INSERT INTO items(code,name,description,kind,params_json,status,cover_asset,active_asset,expired_asset,created_at,updated_at) VALUES('metadata-test','Discount','private description','grant_points','{"points":10}','active','cover','active','expired','now','now') RETURNING id`).Scan(&id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	items, err := s.UsageItemMetadata(context.Background(), []int64{id})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Discount", items[0].Name)
	require.Equal(t, "active", items[0].ActiveAsset)
	require.Equal(t, "expired", items[0].ExpiredAsset)
	items, err = s.UsageItemMetadata(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, items)
}
