package sub2api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/effects"
)

func TestItemBalanceUsesDedicatedInternalAPIAndRetriesExactRequest(t *testing.T) {
	want := effects.BalanceRequest{EffectID: "credit", EventID: "event", UserID: 2, ItemID: 7, Amount: "0.1"}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "/api/v1/internal/items/balance", r.URL.Path)
		require.Equal(t, "POST", r.Method)
		require.Equal(t, "secret", r.Header.Get("X-Internal-Token"))
		require.Empty(t, r.Header.Get("x-api-key"))
		require.Empty(t, r.Header.Get("Authorization"))
		var got effects.BalanceRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		require.Equal(t, want, got)
		if calls == 1 {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"code":503,"message":"retry"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"applied":true}}`))
	}))
	defer server.Close()
	c := NewClient(server.URL, "admin-key")
	require.Error(t, c.ApplyItemBalance(context.Background(), "", want))
	require.Zero(t, calls)
	require.Error(t, c.ApplyItemBalance(context.Background(), "secret", want))
	require.NoError(t, c.ApplyItemBalance(context.Background(), "secret", want))
	require.Equal(t, 2, calls)
}
