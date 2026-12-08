package server

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
)

func TestUpcomingAirdropsRespectVisibilityAndNeverAllowEarlyEntryOrClaims(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	ctx := context.Background()
	item, err := e.app.Store.UpsertItem("upcoming-airdrop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	base := lottery.AirdropConfig{Name: "Upcoming", Enabled: true, Audience: "users", UserIDs: []int64{2}, Mode: "once", Timing: "fixed", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}}
	c, err := e.app.Store.SaveAirdrop(ctx, base)
	require.NoError(t, err)
	for _, name := range []string{"Other audience", "Hidden", "Ineligible", "Disabled"} {
		hidden := base
		hidden.Name = name
		switch name {
		case "Other audience":
			hidden.UserIDs = []int64{999}
		case "Hidden":
			hidden.Visibility = lottery.Visibility{Mode: lottery.VisibilityPartial, AllowedEmails: []string{"hidden@example.test"}}
		case "Ineligible":
			hidden.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionRegisteredDays, MinRegisteredDays: 365000, BonusMode: lottery.BonusNone}}
		case "Disabled":
			hidden.Enabled = false
		}
		_, err = e.app.Store.SaveAirdrop(ctx, hidden)
		require.NoError(t, err)
	}
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, time.Now()))
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()+INTERVAL '5 minutes',ends_at=clock_timestamp()+INTERVAL '10 minutes'`)
	require.NoError(t, err)
	var run int64
	require.NoError(t, tx.QueryRow(`SELECT id FROM airdrop_runs WHERE config_id=$1`, c.ID).Scan(&run))
	require.NoError(t, tx.Commit())
	token := signJWT(e.secret, 2, "user")
	require.Empty(t, mustJSON(t, e.req(t, "GET", "/v1/airdrops", token, nil))["airdrops"])
	list := mustJSON(t, e.req(t, "GET", "/v1/airdrops?include_upcoming=true", token, nil))
	require.NotEmpty(t, list["server_time"])
	require.Len(t, list["airdrops"], 1)
	upcoming := list["airdrops"].([]any)[0].(map[string]any)
	require.Equal(t, "Upcoming", upcoming["name"])
	require.NotContains(t, upcoming, "config")
	require.NotContains(t, upcoming, "invite_deadline")
	for _, path := range []string{fmt.Sprintf("/v1/activities/%d/participate?kind=airdrop&stage=enter", run), fmt.Sprintf("/v1/airdrops/%d/claim", run)} {
		response := e.req(t, "POST", path, token, nil, map[string]string{"Idempotency-Key": "upcoming-check"})
		require.Equal(t, http.StatusConflict, response.StatusCode)
		response.Body.Close()
	}
	tx, err = e.app.Store.Begin()
	require.NoError(t, err)
	var visits, claims int
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM airdrop_visits`).Scan(&visits))
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM airdrop_claims`).Scan(&claims))
	require.NoError(t, tx.Rollback())
	require.Zero(t, visits)
	require.Zero(t, claims)
	sv := New(e.app, e.secret, "test")
	client := &wsClient{userID: 2, airdropState: "stale", send: make(chan wsOutMessage, 4)}
	sv.wsHub.clients[client] = struct{}{}
	sv.wsHub.broadcastAirdrops(ctx)
	require.Len(t, client.send, 1)
	message := <-client.send
	require.Len(t, message.Airdrops, 1)
	require.Equal(t, "Upcoming", message.Airdrops[0].Name)
}
