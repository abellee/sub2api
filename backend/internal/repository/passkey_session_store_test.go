package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestPasskeySessionSurvivesInstanceReplacement(t *testing.T) {
	server := miniredis.RunT(t)
	first := redis.NewClient(&redis.Options{Addr: server.Addr()})
	second := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = second.Close() })
	session := &service.PasskeySession{Kind: "login", WebAuthn: webauthn.SessionData{Challenge: "challenge", RelyingPartyID: "tokenfree.dev"}}
	token, err := NewPasskeySessionStore(first).Store(context.Background(), session, 5*time.Minute)
	require.NoError(t, err)
	require.NoError(t, first.Close())
	store := NewPasskeySessionStore(second)
	got, err := store.Consume(context.Background(), token)
	require.NoError(t, err)
	require.Equal(t, session, got)
	_, err = store.Consume(context.Background(), token)
	require.ErrorIs(t, err, service.ErrPasskeySession)
	token, err = store.Store(context.Background(), session, 5*time.Minute)
	require.NoError(t, err)
	server.FastForward(5 * time.Minute)
	_, err = store.Consume(context.Background(), token)
	require.ErrorIs(t, err, service.ErrPasskeySession)
}
