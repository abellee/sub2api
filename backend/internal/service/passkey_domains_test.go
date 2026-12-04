package service

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/require"
)

type passkeySharedSessionStub struct {
	PasskeySessionStore
	payload []byte
}

func (s *passkeySharedSessionStub) Store(_ context.Context, session *PasskeySession, _ time.Duration) (string, error) {
	var err error
	s.payload, err = json.Marshal(session)
	return "session-token", err
}

func (s *passkeySharedSessionStub) Consume(_ context.Context, _ string) (*PasskeySession, error) {
	if s.payload == nil {
		return nil, ErrPasskeySession
	}
	var session PasskeySession
	err := json.Unmarshal(s.payload, &session)
	s.payload = nil
	return &session, err
}

type passkeyLoginRepoStub struct {
	passkeyPwRepoStub
	record  PasskeyCredentialRecord
	updated bool
}

func (r *passkeyLoginRepoStub) GetByCredentialID(_ context.Context, id []byte) (*PasskeyCredentialRecord, error) {
	if !bytes.Equal(id, r.record.Credential.ID) {
		return nil, ErrPasskeyNotFound
	}
	return &r.record, nil
}

func (r *passkeyLoginRepoStub) ListByUserID(context.Context, int64) ([]PasskeyCredentialRecord, error) {
	return []PasskeyCredentialRecord{r.record}, nil
}

func (r *passkeyLoginRepoStub) UpdateCredential(context.Context, int64, *webauthn.Credential, time.Time) error {
	r.updated = true
	return nil
}

func TestPasskeyDomainsAndLoginAcrossInstances(t *testing.T) {
	cfg := &config.Config{WebAuthn: config.WebAuthnConfig{
		Enabled: true, RPDisplayName: "TokenFree", RPID: "llmfree.work",
		AdditionalRPIDs: []string{"tokenfree.dev"},
		RPOrigins:       []string{"https://llmfree.work", "https://www.llmfree.work", "https://tokenfree.dev", "https://www.tokenfree.dev"},
	}}
	user := &User{ID: 2, Email: "passkey@example.com", Status: StatusActive}
	require.NoError(t, user.SetPassword("test-password"))
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicCOSE, err := cbor.Marshal(map[int]any{1: 1, 3: -8, -1: 6, -2: []byte(public)})
	require.NoError(t, err)
	repo := &passkeyLoginRepoStub{record: PasskeyCredentialRecord{
		UserID: user.ID, UserHandle: bytes.Repeat([]byte{2}, 32),
		Credential: webauthn.Credential{ID: []byte("test-credential"), PublicKey: publicCOSE},
	}}
	sessions := &passkeySharedSessionStub{}
	first, err := NewPasskeyService(cfg, repo, sessions, &passkeyPwUserRepoStub{user: user})
	require.NoError(t, err)
	second, err := NewPasskeyService(cfg, repo, sessions, &passkeyPwUserRepoStub{user: user})
	require.NoError(t, err)
	for _, origin := range cfg.WebAuthn.RPOrigins {
		t.Run(origin, func(t *testing.T) {
			creation, _, err := first.BeginRegistration(context.Background(), user.ID, "test-password", origin)
			require.NoError(t, err)
			assertion, token, err := first.BeginLogin(context.Background(), origin)
			require.NoError(t, err)
			rpID := assertion.Response.RelyingPartyID
			require.Equal(t, creation.Response.RelyingParty.ID, rpID)
			if origin == "https://llmfree.work" || origin == "https://www.llmfree.work" {
				require.Equal(t, "llmfree.work", rpID)
			} else {
				require.Equal(t, "tokenfree.dev", rpID)
			}
			clientData, err := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": assertion.Response.Challenge.String(), "origin": origin, "crossOrigin": false})
			require.NoError(t, err)
			rpHash := sha256.Sum256([]byte(rpID))
			authData := append(rpHash[:], 0x05, 0, 0, 0, 1) // User present and verified, signature counter 1.
			clientHash := sha256.Sum256(clientData)
			signature := ed25519.Sign(private, append(append([]byte{}, authData...), clientHash[:]...))
			encode := base64.RawURLEncoding.EncodeToString
			body, err := json.Marshal(map[string]any{
				"id": encode(repo.record.Credential.ID), "rawId": encode(repo.record.Credential.ID), "type": "public-key",
				"response": map[string]string{"authenticatorData": encode(authData), "clientDataJSON": encode(clientData), "signature": encode(signature), "userHandle": encode(repo.record.UserHandle)},
			})
			require.NoError(t, err)
			request := func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/passkey/finish", bytes.NewReader(body))
				r.Header.Set("Origin", origin)
				return r
			}
			repo.updated = false
			loggedIn, err := second.FinishLogin(context.Background(), token, request())
			require.NoError(t, err)
			require.Equal(t, user.ID, loggedIn.ID)
			require.True(t, repo.updated)
			_, err = second.FinishLogin(context.Background(), token, request())
			require.ErrorIs(t, err, ErrPasskeySession)
		})
	}
	for _, origin := range []string{"", "null", "https://evil.example", "https://evil.llmfree.work", "http://llmfree.work", "https://llmfree.work:8443", "https://llmfree.work.evil.example"} {
		_, _, err := first.BeginLogin(context.Background(), origin)
		require.ErrorIs(t, err, ErrPasskeyVerify, origin)
	}
	_, token, err := first.BeginLogin(context.Background(), "https://llmfree.work")
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/passkey/finish", nil)
	req.Header.Set("Origin", "https://tokenfree.dev")
	_, err = second.FinishLogin(context.Background(), token, req)
	require.ErrorIs(t, err, ErrPasskeySession)
	_, token, err = first.BeginRegistration(context.Background(), user.ID, "test-password", "https://llmfree.work")
	require.NoError(t, err)
	_, err = second.FinishRegistration(context.Background(), user.ID, token, "test", req)
	require.ErrorIs(t, err, ErrPasskeySession)
}
