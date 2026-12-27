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
	check(R2Settings{API: defaultR2APISettings(), Minutes: 5, CleanupMinutes: 1})
	cleanup, retention := 3, 120
	require.NoError(t, svc.SetSettings(ctx, 12, &cleanup, &retention, nil))
	check(R2Settings{API: defaultR2APISettings(), Minutes: 12, CleanupMinutes: 3, RetentionMinutes: 120})
	require.NoError(t, svc.SetSettings(ctx, 7, nil, nil, nil))
	for _, in := range [][3]int{{0, 1, 1}, {1, 0, 1}, {1, 1441, 1}, {1, 1, -1}, {1, 1, 525601}} {
		require.Error(t, svc.SetSettings(ctx, in[0], &in[1], &in[2], nil))
	}
	check(R2Settings{API: defaultR2APISettings(), Minutes: 7, CleanupMinutes: 3, RetentionMinutes: 120})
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
		require.NoError(t, svc.SetSettings(ctx, 5, &cleanup, nil, nil))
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

func TestR2AccountCapacity(t *testing.T) {
	ctx := context.Background()
	repo := r2TestRepo{newMockSettingRepo()}
	svc := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{}, nil)
	repo.data[R2AccountPrefix+"legacy"] = `{"account_id":"legacy"}`
	accounts, err := svc.Accounts(ctx)
	require.NoError(t, err)
	require.Equal(t, R2DefaultCapacity, accounts[0].Capacity)
	for _, capacity := range []int64{-1, 0, 1 << 53} {
		_, err := svc.Save(ctx, R2Account{Capacity: capacity}, "", R2Access{})
		require.ErrorContains(t, err, "R2_CAPACITY")
	}
}

func TestR2Buckets(t *testing.T) {
	ctx := context.Background()
	a := R2Account{AccountID: "0123456789abcdef0123456789abcdef", Name: "media", Capacity: 12_500_000_000}
	repo := r2TestRepo{newMockSettingRepo()}
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	svc := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{}, db)
	a.S3API = "https://" + a.AccountID + ".r2.cloudflarestorage.com"
	a.Configured = true
	access := R2Access{AppKey: "upload-user", Secret: "upload-secret"}
	for range 3 {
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
	edited := a
	edited.Capacity = 5_000_000_000
	_, err = svc.Save(ctx, edited, "", R2Access{})
	require.NoError(t, err)
	accounts, err = svc.Accounts(ctx)
	require.NoError(t, err)
	require.Equal(t, []R2Account{edited}, accounts)
	_, err = svc.Save(ctx, edited, "invalid", R2Access{})
	require.ErrorIs(t, err, errR2Access)
	require.NotContains(t, err.Error(), "invalid")
	again, err := svc.Buckets(ctx, a.AccountID)
	require.NoError(t, err)
	require.Equal(t, buckets, again)
	require.NoError(t, svc.Remove(ctx, a.AccountID))
	require.NoError(t, m.ExpectationsWereMet())
	require.Empty(t, repo.data)
}

func TestR2AccountTokenWithoutAnalytics(t *testing.T) {
	for _, tc := range []struct {
		name    string
		buckets string
		count   int
		metrics bool
	}{
		{"empty", `[]`, 0, false},
		{"single", `[{"name":"photos"}]`, 1, true},
		{"multiple", `[{"name":"photos"},{"name":"video"}]`, 2, true},
		{"no metrics", `[{"name":"photos"}]`, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, m, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			m.ExpectExec("INSERT INTO r2_snapshots").WillReturnResult(sqlmock.NewResult(0, 1))
			repo := r2TestRepo{newMockSettingRepo()}
			svc := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{}, db)
			svc.fixedKey = true
			id := strings.Repeat("a", 32)
			a := R2Account{AccountID: id, S3API: "https://" + id + ".r2.cloudflarestorage.com", Capacity: 20_000_000_000}
			var analytics, metrics int
			svc.client.Transport = r2TestTransport(func(r *http.Request) (*http.Response, error) {
				body := ""
				code := 200
				switch strings.TrimPrefix(r.URL.Path, "/client/v4") {
				case "/accounts/" + id + "/r2/buckets":
					objects := "[]"
					if r.Header.Get("cf-r2-jurisdiction") == "default" {
						objects = tc.buckets
					}
					body = `{"success":true,"result":{"buckets":` + objects + `}}`
				case "/graphql":
					analytics++
					if tc.count == 1 {
						code = 403
					}
					body = `{"errors":[{"message":"access denied"}]}`
				case "/accounts/" + id + "/r2/metrics":
					metrics++
					if !tc.metrics {
						code = 403
					}
					body = `{"success":true,"result":{"standard":{"published":{"objects":4,"payloadSize":200,"metadataSize":12},"uploaded":{"objects":1,"payloadSize":3}},"infrequentAccess":{"published":{"objects":1,"payloadSize":20,"metadataSize":2}}}}`
				default:
					assert.Equal(t, "1", r.URL.Query().Get("max-keys"))
					code = 403
				}
				return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			buckets, err := svc.Save(ctx, a, "r2-admin", R2Access{AppKey: "app", Secret: "secret"})
			require.NoError(t, err)
			require.NotNil(t, buckets)
			require.Len(t, buckets, tc.count)
			require.NotEmpty(t, repo.data[R2AccountPrefix+id])
			require.NoError(t, m.ExpectationsWereMet())
			if tc.count == 0 {
				require.Zero(t, analytics+metrics)
				return
			}
			require.Equal(t, 1, analytics)
			require.Equal(t, 1, metrics)
			if !tc.metrics {
				require.Nil(t, buckets[0].Usage)
				return
			}
			usage := buckets[0].Usage
			if tc.count > 1 {
				require.Nil(t, usage)
				snap, err := svc.fetch(ctx, id, "r2-admin")
				require.NoError(t, err)
				usage = snap.AccountUsage
				snap.Buckets[0].Reserved = 4
				bucket, free := chooseR2(a.Capacity, snap, R2UploadRequest{})
				require.Equal(t, "video", bucket.Name)
				require.Equal(t, a.Capacity-241, free)
			}
			require.NotNil(t, usage)
			require.EqualValues(t, 223, usage.Payload)
			require.EqualValues(t, 14, usage.Metadata)
			require.EqualValues(t, 5, usage.Objects)
			require.EqualValues(t, 1, usage.Uploads)
		})
	}
}

func TestR2APISettingsAndInput(t *testing.T) {
	ctx := context.Background()
	svc := NewR2BucketService(r2TestRepo{newMockSettingRepo()}, reversibleEncryptor{}, &config.Config{}, nil)
	key := &APIKey{UserID: 2, ID: 11, User: &User{ID: 2, Balance: 1}}
	_, err := svc.BeginAPIUpload(ctx, key, 1024, "image/png")
	require.ErrorContains(t, err, "UPLOAD_DISABLED")
	cfg := defaultR2APISettings()
	cfg.Enabled = true
	require.EqualValues(t, 100, cfg.MaxMiB)
	require.EqualValues(t, 1024, cfg.QuotaMiB)
	require.Equal(t, 60, cfg.RetentionMinutes)
	cfg.MaxMiB = 101
	require.Error(t, svc.SetSettings(ctx, 5, nil, nil, &cfg))
	cfg.MaxMiB = 100
	cfg.MinBalance = 2
	require.NoError(t, svc.SetSettings(ctx, 5, nil, nil, &cfg))
	require.NoError(t, svc.SetSettings(ctx, 10, nil, nil, nil))
	got, err := svc.Settings(ctx)
	require.NoError(t, err)
	require.Equal(t, cfg, got.API)
	_, err = svc.BeginAPIUpload(ctx, key, 1024, "image/png")
	require.ErrorContains(t, err, "UPLOAD_BALANCE")
	key.User.Balance = 2
	_, err = svc.BeginAPIUpload(ctx, key, 100<<20+1, "video/mp4")
	require.ErrorContains(t, err, "UPLOAD_SIZE")
	_, err = svc.BeginAPIUpload(ctx, key, 1024, "text/html")
	require.ErrorContains(t, err, "UPLOAD_TYPE")
}
