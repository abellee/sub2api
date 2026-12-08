package server

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestItemAnimationSettingsRequireAdminAndValidateInterval(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	path := "/v1/admin/points/items/settings"
	admin := signJWT(e.secret, 2, "admin")
	user := signJWT(e.secret, 2, "user")
	for _, method := range []string{"GET", "PUT"} {
		r := e.req(t, method, path, user, map[string]any{"interval_seconds": 10})
		require.Equal(t, 403, r.StatusCode)
		r.Body.Close()
	}
	require.EqualValues(t, 0, mustJSON(t, e.req(t, "GET", path, admin, nil))["interval_seconds"])
	for _, value := range []any{nil, -1, 86401, 1.5, "10"} {
		r := e.req(t, "PUT", path, admin, map[string]any{"interval_seconds": value})
		require.Equal(t, 400, r.StatusCode)
		r.Body.Close()
	}
	for _, value := range []int{10, 86400, 0} {
		require.EqualValues(t, value, mustJSON(t, e.req(t, "PUT", path, admin, map[string]any{"interval_seconds": value}))["interval_seconds"])
	}
}
