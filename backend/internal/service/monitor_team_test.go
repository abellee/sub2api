package service

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type teamTestCodec struct{}

func (teamTestCodec) Encrypt(p string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(p)), nil
}
func (teamTestCodec) Decrypt(c string) (string, error) {
	v, err := base64.StdEncoding.DecodeString(c)
	return string(v), err
}

type teamTransport func(*http.Request) *http.Response

func (f teamTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func teamResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestMonitorTeamSharing(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema, err := os.ReadFile("../../migrations/314_monitor_team_upstreams.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	store := NewMonitorConfigStore(db, teamTestCodec{})
	var queries atomic.Int32
	var status atomic.Int32
	status.Store(200)
	store.team.http.Transport = teamTransport(func(r *http.Request) *http.Response {
		queries.Add(1)
		if r.URL.Path != "/v1/usage" || r.Header.Get("x-api-key") != "test-key" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("unexpected request")
		}
		return teamResponse(int(status.Load()), `{"remaining":"42","ignored":"test-key"}`)
	})
	ctx := t.Context()
	add := TeamChange{Action: "save", Config: TeamProvider{Name: "upstream", Address: "https://example.org", Mode: "sub2api", LoginURL: "https://example.org/private"}, Key: "test-key"}
	saved, err := store.ChangeTeam(ctx, 7, add)
	require.NoError(t, err)
	require.True(t, saved.Owned)
	require.Equal(t, 42., *saved.Balance.Amount)
	id := saved.Config.ID
	var ciphertext string
	require.NoError(t, db.QueryRow("SELECT ciphertext FROM monitor_team_upstreams").Scan(&ciphertext))
	require.NotContains(t, ciphertext, add.Key)
	for _, user := range []int64{7, 8, 9} {
		list, err := store.TeamBalances(ctx, user, "")
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.Equal(t, user == 7, list[0].Owned)
		require.Equal(t, id, list[0].Config.ID)
		raw, err := json.Marshal(list)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"amount":42`)
		require.NotContains(t, string(raw), add.Key)
		if user != 7 {
			require.NotContains(t, string(raw), "example.org")
		}
	}
	require.Equal(t, int32(1), queries.Load())
	edit := TeamChange{Action: "save", Revision: saved.Revision, Config: saved.Config}
	remove := TeamChange{Action: "remove", Revision: saved.Revision, Config: saved.Config}
	_, err = store.ChangeTeam(ctx, 8, edit)
	require.ErrorIs(t, err, ErrTeamConflict)
	_, err = store.ChangeTeam(ctx, 8, remove)
	require.ErrorIs(t, err, ErrTeamConflict)
	edit.Config.Address = "https://other.example"
	_, err = store.ChangeTeam(ctx, 7, edit)
	require.Error(t, err)
	require.Equal(t, int32(1), queries.Load())
	edit.Config.Address = saved.Config.Address
	limit := 25.25
	edit.Config.LowBalanceThreshold = &limit
	changed, err := store.ChangeTeam(ctx, 7, edit)
	require.NoError(t, err)
	require.Equal(t, int32(1), queries.Load())
	require.Equal(t, 42., *changed.Balance.Amount)
	peer, err := store.TeamBalances(ctx, 8, "")
	require.NoError(t, err)
	require.Equal(t, limit, *peer[0].Config.LowBalanceThreshold)
	require.Empty(t, peer[0].Config.Address)
	edit.Revision = changed.Revision
	zero := 0.
	edit.Config.LowBalanceThreshold = &zero
	edit.Config.Name = "renamed"
	updated, err := store.ChangeTeam(ctx, 7, edit)
	require.NoError(t, err)
	require.Equal(t, int64(3), updated.Revision)
	_, err = store.ChangeTeam(ctx, 7, remove)
	require.ErrorIs(t, err, ErrTeamConflict)
	status.Store(503)
	list, err := store.TeamBalances(ctx, 8, id)
	require.NoError(t, err)
	require.Equal(t, "renamed", list[0].Config.Name)
	require.Equal(t, 0., *list[0].Config.LowBalanceThreshold)
	require.Equal(t, 1, list[0].Retry)
	require.Equal(t, 42., *list[0].Balance.Amount)
	require.Contains(t, list[0].Error, "503")
	status.Store(403)
	list, err = store.TeamBalances(ctx, 7, id)
	require.NoError(t, err)
	require.Zero(t, list[0].Next)
	require.NotEmpty(t, list[0].Error)
	remove.Revision = updated.Revision
	_, err = store.ChangeTeam(ctx, 7, remove)
	require.NoError(t, err)
	list, err = store.TeamBalances(ctx, 8, "")
	require.NoError(t, err)
	require.Empty(t, list)
}

func TestMonitorTeamNewAPI(t *testing.T) {
	team := newMonitorTeam()
	var units int
	team.http.Transport = teamTransport(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/api/status":
			units++
			require.Empty(t, r.Header.Get("Authorization"))
			return teamResponse(200, `{"data":{"quota_per_unit":"100000"}}`)
		case "/api/user/self":
			require.Equal(t, "15", r.Header.Get("New-Api-User"))
			return teamResponse(200, `{"data":{"quota":200000}}`)
		default:
			require.Equal(t, "/api/usage/token/", r.URL.Path)
			return teamResponse(200, `{"data":{"total_available":300000,"user_quota":{"total_available":400000}}}`)
		}
	})
	for mode, want := range map[string]float64{"new_api_user": 2, "new_api_key": 4, "new_api_token": 3} {
		p := TeamProvider{Mode: mode, UserID: 15, Address: "https://example.org"}
		b, msg, _ := team.probe(t.Context(), p, "demo")
		require.Empty(t, msg)
		require.Equal(t, want, *b.Amount)
		require.Equal(t, mode == "new_api_token", b.Limited)
	}
	require.Equal(t, 1, units)
}
