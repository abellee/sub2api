package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
)

func TestItemGrantPushDeduplicatesAndCannotCrossUserIdentity(t *testing.T) {
	h := newWSHub(nil)
	c := &wsClient{userID: 2, send: make(chan []byte, 4)}
	grants := []store.ItemGrant{{ID: 1, UserID: 2, ItemID: 7}, {ID: 2, UserID: 0, ItemID: 8}, {ID: 3, UserID: 2, ItemID: 9}}
	h.sendItemGrants(c, grants)
	require.Len(t, c.send, 2)
	first := readQueuedWSMessage(t, c)
	require.Equal(t, "item_granted", first.Type)
	require.EqualValues(t, 1, first.ItemGrant.ID)
	require.EqualValues(t, 3, readQueuedWSMessage(t, c).ItemGrant.ID)
	h.sendItemGrants(c, grants)
	require.Empty(t, c.send)
}

func TestWebSocketReceivesCommittedGrantWithoutWaitingForEligibilityTick(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	sv := New(e.app, e.secret, "test")
	httpServer := httptest.NewServer(sv.Handler())
	defer httpServer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sv.RunWSHub(ctx)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(httpServer.URL, "http")+"/v1/ws?token="+signJWT(e.secret, 2, "user"), nil)
	if response != nil {
		defer response.Body.Close()
	}
	require.NoError(t, err)
	defer conn.Close()
	id, err := e.app.Store.UpsertItem("ws-shield", "Shield", "Description", "usage_credit", `{"credit":"1","min_percent":10,"exhaust_percent":5}`)
	require.NoError(t, err)
	require.NoError(t, e.app.Store.AddUserItems(2, id, 2))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	var msg wsOutMessage
	for {
		require.NoError(t, conn.ReadJSON(&msg))
		if msg.Type == "item_granted" {
			break
		}
	}
	require.Equal(t, "item_granted", msg.Type)
	require.NotNil(t, msg.ItemGrant)
	require.EqualValues(t, 2, msg.ItemGrant.UserID)
	require.Equal(t, "Shield", msg.ItemGrant.Name)
	require.Equal(t, 2, msg.ItemGrant.Quantity)
	require.Equal(t, "1", msg.ItemGrant.Effect.Credit)
}
