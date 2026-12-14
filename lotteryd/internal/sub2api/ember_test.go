package sub2api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
)

func TestEmberPayout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/internal/ember/payout", r.URL.Path)
		assert.Equal(t, "POST", r.Method)
		assert.Equal(t, "internal", r.Header.Get("X-Internal-Token"))
		var req map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, float64(1), req["winner_id"])
		assert.Equal(t, float64(2), req["user_id"])
		assert.Equal(t, float64(3), req["activity_id"])
		if req["amount"] == "1.23" {
			w.Write([]byte(`{"code":0,"data":{"applied":true}}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":409,"message":"insufficient"}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "")
	ctx := context.Background()
	winner := lottery.Winner{ID: 1, UserID: 2, ActivityID: 3, Value: 1.23}
	require.Error(t, c.ApplyEmberPayout(ctx, "", winner))
	require.NoError(t, c.ApplyEmberPayout(ctx, "internal", winner))
	winner.Value = 999
	require.ErrorContains(t, c.ApplyEmberPayout(ctx, "internal", winner), "409")
}
