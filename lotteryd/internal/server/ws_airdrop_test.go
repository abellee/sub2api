package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
)

func TestAirdropSocketSendsServerClockInitialStateAndRequestedRefresh(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(e.srv.URL, "http")+"/v1/ws?token="+signJWT(e.secret, 2, "user"), nil)
	if response != nil {
		defer response.Body.Close()
	}
	require.NoError(t, err)
	defer conn.Close()
	read := func(kind string) wsOutMessage {
		t.Helper()
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		for {
			var message wsOutMessage
			require.NoError(t, conn.ReadJSON(&message))
			if message.Type == kind {
				require.NotNil(t, message.ServerTime)
				require.WithinDuration(t, time.Now().UTC(), *message.ServerTime, 5*time.Second)
				return message
			}
		}
	}
	require.Empty(t, read("airdrop_state").Airdrops)
	require.NoError(t, conn.WriteJSON(map[string]string{"type": "ping"}))
	read("pong")
	ctx := context.Background()
	item, err := e.app.Store.UpsertItem("ws-upcoming", "Socket supplies", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := e.app.Store.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "WS supply", Enabled: true, Mode: "once", Timing: "fixed", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}})
	require.NoError(t, err)
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, time.Now()))
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()+INTERVAL '5 minutes',ends_at=clock_timestamp()+INTERVAL '10 minutes' WHERE config_id=$1`, c.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.NoError(t, conn.WriteJSON(map[string]string{"type": "airdrop_sync"}))
	state := read("airdrop_state")
	require.Len(t, state.Airdrops, 1)
	require.Equal(t, "WS supply", state.Airdrops[0].Name)
	require.Len(t, state.Airdrops[0].PrizePool, 1)
	// Even unchanged data is resent on a reconnect/resume request for a fresh clock.
	require.NoError(t, conn.WriteJSON(map[string]string{"type": "airdrop_sync"}))
	require.Len(t, read("airdrop_state").Airdrops, 1)
	c.Enabled = false
	_, err = e.app.Store.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	require.NoError(t, conn.WriteJSON(map[string]string{"type": "airdrop_sync"}))
	require.Empty(t, read("airdrop_state").Airdrops)
}
