package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestItemExpiryMigrationPreservesLegacyPartialCreditAndCanRestart(t *testing.T) {
	dsn := os.Getenv("LOTTERYD_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("set LOTTERYD_TEST_PG_DSN to run PostgreSQL-backed tests")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/postgres"
	admin, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	defer admin.Close()
	name := fmt.Sprintf("lottery_test_expiry_migration_%d", time.Now().UnixNano())
	_, err = admin.Exec(`CREATE DATABASE ` + name)
	require.NoError(t, err)
	defer func() {
		_, err := admin.Exec(`DROP DATABASE ` + name + ` WITH (FORCE)`)
		require.NoError(t, err)
	}()
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(pointsSchemaSQL + usageCreditSchemaSQL)
	require.NoError(t, err)
	s := &Store{db: db}
	id, err := s.UpsertItem("legacy", "Legacy", "", "usage_credit", `{"credit":"1","min_percent":100,"exhaust_percent":10}`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO user_items(user_id,item_id,quantity,created_at,updated_at) VALUES(2,$1,2,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`, id)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO user_item_credit(user_id,item_id,initial_units,remaining_units,config) VALUES(2,$1,100000000,60000000,'{"credit":"1","min_percent":100,"exhaust_percent":10}')`, id)
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(itemExpirySchemaSQL)
		require.NoError(t, err)
		var remaining, batch int64
		require.NoError(t, db.QueryRow(`SELECT remaining_units,batch_id FROM user_item_credit WHERE user_id=2 AND item_id=$1`, id).Scan(&remaining, &batch))
		require.EqualValues(t, 60000000, remaining)
		require.Zero(t, batch)
		var quantity int
		require.NoError(t, db.QueryRow(`SELECT quantity FROM user_items WHERE user_id=2 AND item_id=$1`, id).Scan(&quantity))
		require.Equal(t, 2, quantity)
	}
}
