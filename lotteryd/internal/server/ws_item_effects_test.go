package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"lotteryd/api/events"
	"lotteryd/internal/store"
)

func TestItemEffectMessagesDeduplicateAndStayWithinUser(t *testing.T) {
	h := newWSHub(nil)
	c := &wsClient{userID: 2, send: make(chan []byte, 4)}
	receipts := []store.ItemEffectReceipt{{ID: "a", UserID: 2, ItemID: 7, CompletedAt: time.Now()}, {ID: "foreign", UserID: 99999}, {ID: "b", UserID: 2, ItemID: 8, CompletedAt: time.Now()}}
	h.sendItemEffects(c, receipts)
	require.Len(t, c.send, 2)
	msg := readQueuedWSMessage(t, c)
	require.Equal(t, "item_effect_completed", msg.Type)
	require.Equal(t, "a", msg.ItemEffect.ID)
	require.Equal(t, "b", readQueuedWSMessage(t, c).ItemEffect.ID)
	h.sendItemEffects(c, receipts)
	require.Empty(t, c.send)
}

func TestCompletedItemEffectPushAndReadAPIUseAuthenticatedIdentity(t *testing.T) {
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
	id, err := e.app.Store.UpsertItem("ws-use", "Use", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET animation_asset='use-art',animation_target='points_sidebar' WHERE id=$1`, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, err = e.app.Store.SaveEventRule(ctx, store.EventRule{Name: "use", EventType: "announcement.read", Enabled: true, Probability: 1000000, Recipient: "user", EveryN: 1, Action: store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1}})
	require.NoError(t, err)
	require.NoError(t, e.app.Store.ReceiveEvent(ctx, events.Event{ID: "ws-use", Type: "announcement.read", Source: "test", UserID: 2, OccurredAt: time.Now()}))
	worked, err := e.app.Store.ProcessNextEvent(ctx)
	require.NoError(t, err)
	require.True(t, worked)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	var msg wsOutMessage
	for {
		require.NoError(t, conn.ReadJSON(&msg))
		if msg.Type == "item_effect_completed" {
			break
		}
	}
	require.EqualValues(t, 2, msg.ItemEffect.UserID)
	require.Equal(t, "points_sidebar", msg.ItemEffect.Target)
	data := mustJSON(t, e.req(t, "GET", "/v1/me/items/effects?user_id=99999", signJWT(e.secret, 2, "user"), nil))
	require.Len(t, data["items"].([]any), 1)
}
