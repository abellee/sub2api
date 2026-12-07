package store_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestDuplicateManagedItemPreservesAllConfiguration(t *testing.T) {
	st := storetest.Open(t)
	tx, err := st.Begin()
	require.NoError(t, err)
	var source int64
	require.NoError(t, tx.QueryRow(`INSERT INTO items(code,name,description,kind,params_json,status,cover_asset,active_asset,expired_asset,animation_asset,general_animation_asset,use_animation_asset,animation_target,usage_scope,use_mode,requires_event,created_at,updated_at)
	 VALUES('source','道具','说明','usage_credit','{"credit":"5","min_percent":50,"exhaust_percent":10}','disabled','cover','active','expired','animation','general','legacy','items_sidebar','{"models":["neon"],"group_ids":[174,999],"deduction_limits":[{"amount":"1","duration":5,"unit":"hour"}]}','active',false,'2000-01-01','2000-01-01') RETURNING id`).Scan(&source))
	require.NoError(t, tx.Commit())
	var previous int64
	for range 2 {
		copied, err := st.DuplicateManagedItem(source)
		require.NoError(t, err)
		require.NotEqual(t, source, copied)
		require.NotEqual(t, previous, copied)
		previous = copied
		tx, err := st.Begin()
		require.NoError(t, err)
		var equal bool
		var code, created string
		require.NoError(t, tx.QueryRow(`SELECT (to_jsonb(a)-ARRAY['id','code','created_at','updated_at'])=(to_jsonb(b)-ARRAY['id','code','created_at','updated_at']),b.code,b.created_at FROM items a JOIN items b ON b.id=$2 WHERE a.id=$1`, source, copied).Scan(&equal, &code, &created))
		require.True(t, equal)
		require.Regexp(t, `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}$`, code)
		require.NotEqual(t, "2000-01-01", created)
		require.NoError(t, tx.Rollback())
	}
	_, err = st.DuplicateManagedItem(source + 999)
	require.ErrorIs(t, err, sql.ErrNoRows)
	_, err = st.DuplicateManagedItem(0)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
}
