//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type r2TestRepo struct{ *mockSettingRepo }

func (r r2TestRepo) ListR2Accounts(_ context.Context) ([]string, error) {
	var values []string
	for _, v := range r.data {
		values = append(values, v)
	}
	return values, nil
}

func TestR2Buckets(t *testing.T) {
	ctx := context.Background()
	a := R2Account{AccountID: "0123456789abcdef0123456789abcdef", Name: "media"}
	repo := r2TestRepo{newMockSettingRepo()}
	svc := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{})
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
	_, err := svc.Save(ctx, a, "valid")
	require.Error(t, err)
	require.Empty(t, repo.data)
	svc.fixedKey = true
	buckets, err := svc.Save(ctx, a, "valid")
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
		_, err = svc.Save(ctx, a, token)
		require.Error(t, err)
		require.NotContains(t, err.Error(), token)
	}
	again, err := svc.Buckets(ctx, a.AccountID)
	require.NoError(t, err)
	require.Equal(t, buckets, again)
	require.NoError(t, svc.Remove(ctx, a.AccountID))
	require.Empty(t, repo.data)
}
