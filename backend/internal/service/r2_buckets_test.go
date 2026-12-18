//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type r2TestTransport func(*http.Request) (*http.Response, error)

func (f r2TestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type r2TestRepo struct{ *mockSettingRepo }

func (r r2TestRepo) ListR2Accounts(_ context.Context) ([]string, error) {
	var values []string
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, v := range r.data {
		if !strings.HasPrefix(key, R2AccountPrefix) {
			continue
		}
		values = append(values, v)
	}
	return values, nil
}

func TestR2Settings(t *testing.T) {
	ctx := context.Background()
	svc := NewR2BucketService(r2TestRepo{newMockSettingRepo()}, reversibleEncryptor{}, &config.Config{}, nil)
	check := func(expected R2Settings) {
		t.Helper()
		got, err := svc.Settings(ctx)
		require.NoError(t, err)
		require.Equal(t, expected, got)
	}
	check(R2Settings{Minutes: 5, CleanupMinutes: 1})
	cleanup, retention := 3, 120
	require.NoError(t, svc.SetSettings(ctx, 12, &cleanup, &retention))
	check(R2Settings{Minutes: 12, CleanupMinutes: 3, RetentionMinutes: 120})
	require.NoError(t, svc.SetSettings(ctx, 7, nil, nil))
	for _, in := range [][3]int{{0, 1, 1}, {1, 0, 1}, {1, 1441, 1}, {1, 1, -1}, {1, 1, 525601}} {
		require.Error(t, svc.SetSettings(ctx, in[0], &in[1], &in[2]))
	}
	check(R2Settings{Minutes: 7, CleanupMinutes: 3, RetentionMinutes: 120})
}

func TestR2CleanupReschedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		svc := NewR2BucketService(r2TestRepo{newMockSettingRepo()}, reversibleEncryptor{}, &config.Config{}, nil)
		runs := 0
		svc.wg.Add(1)
		go svc.runTimer(ctx, svc.cleanWake, r2CleanupIntervalKey, 1, func(context.Context) { runs++ })
		synctest.Wait()
		require.Equal(t, 1, runs)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Equal(t, 2, runs)
		cleanup := 3
		require.NoError(t, svc.SetSettings(ctx, 5, &cleanup, nil))
		synctest.Wait()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		require.Equal(t, 2, runs)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Equal(t, 3, runs)
		cancel()
		svc.wg.Wait()
	})
}

func TestR2Buckets(t *testing.T) {
	ctx := context.Background()
	a := R2Account{AccountID: "0123456789abcdef0123456789abcdef", Name: "media"}
	repo := r2TestRepo{newMockSettingRepo()}
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	svc := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{}, db)
	a.S3API = "https://" + a.AccountID + ".r2.cloudflarestorage.com"
	a.Configured = true
	access := R2Access{AppKey: "upload-user", Secret: "upload-secret"}
	for range 2 {
		m.ExpectExec("INSERT INTO r2_snapshots").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	m.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"busy"}).AddRow(false))
	m.ExpectExec("DELETE FROM r2_snapshots").WillReturnResult(sqlmock.NewResult(0, 1))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		if token == "Bearer invalid" {
			http.Error(w, "invalid", 403)
			return
		}
		if token == "Bearer analytics-denied" && r.URL.Path == "/graphql" {
			_, _ = io.WriteString(w, `{"errors":[{"message":"analytics-denied"}]}`)
			return
		}
		if r.URL.Path == "/graphql" {
			assert.Equal(t, "POST", r.Method)
			assert.Equal(t, "Bearer valid", token)
			var body struct {
				Query     string
				Variables map[string]string
			}
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, a.AccountID, body.Variables["accountTag"])
			assert.Contains(t, body.Query, "datetime_DESC")
			_, _ = io.WriteString(w, `{"data":{"viewer":{"accounts":[{"usage":[
 {"dimensions":{"bucketName":"photos","datetime":"2026-12-17T08:00:00Z"},"max":{"payload_bytes":200,"metadata_bytes":10,"objects":2,"uploads":1}},
 {"dimensions":{"bucketName":"eu_photos","datetime":"2026-12-17T08:00:00Z"},"max":{"payload_bytes":0,"metadata_bytes":0}},
 {"dimensions":{"bucketName":"photos","datetime":"2026-12-17T07:00:00Z"},"max":{"payload_bytes":300}}
 ]}]}}}`)
			return
		}
		assert.Equal(t, "GET", r.Method)
		assert.Equal(t, "/accounts/"+a.AccountID+"/r2/buckets", r.URL.Path)
		switch r.Header.Get("cf-r2-jurisdiction") {
		case "default":
			if r.URL.Query().Get("cursor") == "next+/=" {
				_, _ = io.WriteString(w, `{"success":true,"result":{"buckets":[{"name":"new"}]}}`)
			} else {
				_, _ = io.WriteString(w, `{"success":true,"result":{"buckets":[{"name":"photos","location":"apac","storage_class":"Standard"}]},"result_info":{"cursor":"next+/="}}`)
			}
		case "eu":
			_, _ = io.WriteString(w, `{"success":true,"result":{"buckets":[{"name":"photos","location":"weur"}]}}`)
		default:
			http.Error(w, "unavailable jurisdiction", 403)
		}
	}))
	defer server.Close()
	svc.apiURL = server.URL
	svc.client.Transport = r2TestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != server.Listener.Addr().String() {
			return &http.Response{StatusCode: 403, Body: http.NoBody, Header: http.Header{}}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	_, err = svc.Save(ctx, a, "valid", access)
	require.Error(t, err)
	require.Empty(t, repo.data)
	svc.fixedKey = true
	buckets, err := svc.Save(ctx, a, "valid", access)
	require.NoError(t, err)
	require.Len(t, buckets, 3)
	require.Equal(t, &R2Usage{MeasuredAt: "2026-12-17T08:00:00Z", Payload: 200, Metadata: 10, Objects: 2, Uploads: 1}, buckets[0].Usage)
	require.Nil(t, buckets[1].Usage)
	require.Equal(t, "eu", buckets[2].Jurisdiction)
	require.NotNil(t, buckets[2].Usage)
	require.Zero(t, buckets[2].Usage.Payload)
	require.Contains(t, repo.data[R2AccountPrefix+a.AccountID], "enc:valid")
	accounts, err := svc.Accounts(ctx)
	require.NoError(t, err)
	require.Equal(t, []R2Account{a}, accounts)
	data, err := json.Marshal(accounts)
	require.NoError(t, err)
	require.NotContains(t, string(data), "token")
	require.NotContains(t, string(data), "valid")
	for _, token := range []string{"invalid", "analytics-denied"} {
		_, err = svc.Save(ctx, a, token, R2Access{})
		require.Error(t, err)
		require.NotContains(t, err.Error(), token)
	}
	again, err := svc.Buckets(ctx, a.AccountID)
	require.NoError(t, err)
	require.Equal(t, buckets, again)
	require.NoError(t, svc.Remove(ctx, a.AccountID))
	require.NoError(t, m.ExpectationsWereMet())
	require.Empty(t, repo.data)
}
