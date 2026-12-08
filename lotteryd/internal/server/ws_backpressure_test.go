package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
)

func readQueuedWSMessage(t *testing.T, c *wsClient) wsOutMessage {
	t.Helper()
	var msg wsOutMessage
	require.NoError(t, json.Unmarshal(<-c.send, &msg))
	return msg
}

func TestWebSocketDeliversLargeReplayAndLiveMessages(t *testing.T) {
	h := newWSHub(nil)
	sv := &Server{wsHub: h}
	connected := make(chan *wsClient, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c := &wsClient{conn: conn, userID: 2, send: make(chan []byte, wsSendQueueSize)}
		h.add(c)
		connected <- c
		go sv.wsWritePump(c)
		sv.wsReadPump(c)
	}))
	defer srv.Close()
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if response != nil {
		defer response.Body.Close()
	}
	require.NoError(t, err)
	defer conn.Close()
	c := <-connected
	defer h.remove(c)
	const count = 10_000
	receipts := make([]store.ItemEffectReceipt, count)
	for i := range receipts {
		receipts[i] = store.ItemEffectReceipt{ID: fmt.Sprint(i), UserID: 2, ItemID: 7}
	}
	sent := make(chan bool, 1)
	go func() {
		c.mu.Lock()
		h.sendItemEffects(c, receipts)
		// Replaying the same durable receipts must not duplicate them.
		h.sendItemEffects(c, receipts)
		c.mu.Unlock()
		sent <- h.trySend(c, wsOutMessage{Type: "pong"})
	}()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(20*time.Second)))
	for i := 0; i < count; i++ {
		var msg wsOutMessage
		require.NoError(t, conn.ReadJSON(&msg), "receipt %d", i)
		require.Equal(t, "item_effect_completed", msg.Type)
		require.Equal(t, fmt.Sprint(i), msg.ItemEffect.ID)
	}
	var msg wsOutMessage
	require.NoError(t, conn.ReadJSON(&msg))
	require.Equal(t, "pong", msg.Type)
	require.True(t, <-sent)
	require.True(t, h.trySend(c, wsOutMessage{Type: "live_after_replay"}))
	require.NoError(t, conn.ReadJSON(&msg))
	require.Equal(t, "live_after_replay", msg.Type)
}

func TestWebSocketBlockedSendCancelsWithoutBlockingOtherClients(t *testing.T) {
	h := newWSHub(nil)
	c := &wsClient{userID: 2, send: make(chan []byte, 1)}
	h.add(c)
	require.True(t, h.trySend(c, wsOutMessage{Type: "first"}))
	started, result := make(chan struct{}), make(chan bool, 1)
	go func() { close(started); result <- h.trySend(c, wsOutMessage{Type: "blocked"}) }()
	<-started
	other := &wsClient{userID: 2, send: make(chan []byte, 1)}
	h.add(other)
	defer h.remove(other)
	require.True(t, h.trySend(other, wsOutMessage{Type: "independent"}))
	h.closeAll()
	select {
	case ok := <-result:
		require.False(t, ok)
	case <-time.After(time.Second):
		t.Fatal("send did not cancel")
	}
	require.False(t, h.trySend(c, wsOutMessage{Type: "after_close"}))
}

func TestWebSocketSlowClientTimesOutAndOversizedMessagesAreRejected(t *testing.T) {
	h := newWSHub(nil)
	c := &wsClient{userID: 2, send: make(chan []byte, 1)}
	h.add(c)
	require.True(t, h.trySend(c, wsOutMessage{Type: "first"}))
	start := time.Now()
	require.False(t, h.trySend(c, wsOutMessage{Type: "blocked"}))
	require.GreaterOrEqual(t, time.Since(start), wsWriteWait)
	select {
	case <-c.done:
	default:
		t.Fatal("slow client remained connected")
	}
	large := &wsClient{userID: 2, send: make(chan []byte, 1)}
	h.add(large)
	require.False(t, h.trySend(large, wsOutMessage{Type: "item_effect_completed", ItemEffect: &store.ItemEffectReceipt{Name: strings.Repeat("x", wsMaxMessageBytes)}}))
	require.Empty(t, large.send)
	select {
	case <-large.done:
	default:
		t.Fatal("oversized message did not close client")
	}
}

func TestWebSocketHubShutdownClosesClients(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	h := New(e.app, e.secret, "test").wsHub
	c := &wsClient{userID: 2, send: make(chan []byte, 1)}
	h.add(c)
	ctx, cancel := context.WithCancel(context.Background())
	exited := make(chan struct{})
	go func() { h.Run(ctx); close(exited) }()
	cancel()
	select {
	case <-c.done:
	case <-time.After(time.Second):
		t.Fatal("shutdown left client connected")
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("hub did not stop")
	}
}
