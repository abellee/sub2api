//go:build unit

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/appcatalog"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func catalogReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}

func TestAppCatalogSources(t *testing.T) {
	s := NewAppCatalogService(nil)
	s.updates.Transport = r2TestTransport(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(req.URL.Path, ".msix"):
			r := catalogReply("")
			r.Header.Set("Last-Modified", "Mon, 28 Dec 2026 23:54:52 GMT")
			return r, nil
		case strings.HasSuffix(req.URL.Path, "appcast.xml"):
			return catalogReply(`<rss><channel><item><shortVersionString>1.2.3</shortVersionString><enclosure url="https://persistent.oaistatic.com/codex-app-prod/build.zip" length="123" /></item></channel></rss>`), nil
		case req.URL.Host == "antigravity.google":
			return catalogReply(strings.Repeat(`<a href="https://storage.googleapis.com/antigravity-public/antigravity-hub/2.43.1-123/windows-x64/Antigravity-x64.exe">`, 2)), nil
		case strings.HasSuffix(req.URL.Path, "RELEASES.json"):
			return catalogReply(`{"currentRelease":"20.10.1","releases":[{"updateTo":{"url":"https://downloads.claude.ai/releases/darwin/universal/20.10.1/Claude-abcd.zip"}}]}`), nil
		case strings.HasSuffix(req.URL.Path, "Packages"):
			arch := "amd64"
			if strings.Contains(req.URL.Path, "arm64") {
				arch = "arm64"
			}
			return catalogReply("Package: claude-desktop\nArchitecture: " + arch + "\nVersion: 20.10.1\nSize: 123\nSHA256: abc\nFilename: pool/test.deb"), nil
		default:
			t.Errorf("unexpected source %s", req.URL)
			return catalogReply(""), nil
		}
	})
	for address, count := range map[string]int{"https://antigravity.google/": 1, "https://openai.com/codex/": 3, "https://claude.com/download": 5} {
		src := detectCatalogSource(appcatalog.App{OfficialURL: address})
		files, err := s.discoverAssets(context.Background(), src)
		require.NoError(t, err)
		require.Len(t, files, count)
		for _, f := range files {
			require.NotEmpty(t, f.Version)
			require.NotEmpty(t, f.Slot)
		}
	}
	require.Empty(t, detectCatalogSource(appcatalog.App{OfficialURL: "https://example.org"}).Kind)
	require.Equal(t, "direct", detectCatalogSource(appcatalog.App{DownloadPageURL: "https://example.org/latest.exe"}).Kind)
	require.False(t, (catalogAsset{Version: "v1.2.0"}).newerThan(catalogFile{UploadID: "a", Version: "1.10.0"}))
}

func TestAppCatalogInstallerLifecycle(t *testing.T) {
	port := os.Getenv("APP_CATALOG_TEST_PG_PORT")
	if port == "" {
		t.Skip("requires disposable catalog_test PostgreSQL")
	}
	db, err := sql.Open("postgres", "postgres://postgres@127.0.0.1:"+port+"/catalog_test?sslmode=disable&connect_timeout=4")
	require.NoError(t, err)
	defer db.Close()
	for _, name := range []string{"295_r2_direct_uploads", "296_r2_cleanup", "297_r2_account_usage", "315_r2_api_uploads", "321_app_catalog_updates", "323_app_catalog_download_counts"} {
		raw, err := os.ReadFile("../../migrations/" + name + ".sql")
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	ctx := context.Background()
	store, err := appcatalog.OpenStore(filepath.Join(t.TempDir(), "apps.db"))
	require.NoError(t, err)
	defer store.Close()
	server := httptest.NewServer((&appcatalog.Server{Store: store}).Handler())
	defer server.Close()
	var failHead, expire, failUpload atomic.Bool
	var objects sync.Map
	var puts atomic.Int32
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			assert.True(t, r.URL.Query().Has("lifecycle"))
			if expire.Load() {
				fmt.Fprint(w, "<LifecycleConfiguration><Rule><Status>Enabled</Status><Expiration><Days>1</Days></Expiration></Rule></LifecycleConfiguration>")
			} else {
				fmt.Fprint(w, "<LifecycleConfiguration/>")
			}
		case "PUT":
			puts.Add(1)
			if failUpload.Load() {
				w.WriteHeader(403)
				return
			}
			data, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			objects.Store(r.URL.Path, string(data))
			w.Header().Set("ETag", `"package"`)
		case "HEAD":
			if failHead.Load() {
				w.WriteHeader(404)
				return
			}
			data, ok := objects.Load(r.URL.Path)
			if !ok {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(data.(string))))
			w.Header().Set("ETag", `"package"`)
		case "DELETE":
			objects.Delete(r.URL.Path)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer storage.Close()
	repo := r2TestRepo{newMockSettingRepo()}
	r2 := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{}, db)
	account := "catalog-test"
	cred := r2Credential{R2Account: R2Account{AccountID: account, Configured: true, Capacity: 1 << 30, S3API: storage.URL, Endpoint: "https://cdn.example.org/{bucket}"}, EncryptedAccess: `enc:{"app_key":"test","secret_app_key":"test"}`}
	raw, _ := json.Marshal(cred)
	repo.data[R2AccountPrefix+account] = string(raw)
	repo.data[r2RetentionKey] = "1"
	require.NoError(t, r2.storeSnapshot(ctx, account, R2Snapshot{Buckets: []R2Bucket{{Name: "apps", Jurisdiction: "default", Usage: &R2Usage{}}}}))
	s := NewAppCatalogService(nil)
	s.baseURL = server.URL
	s.r2 = r2
	version := "1.0.0"
	binary := "MZtest"
	s.updates.Transport = r2TestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.github.com" {
			return catalogReply(fmt.Sprintf(`{"tag_name":"v%s","assets":[{"name":"Demo-%s.exe","size":6,"browser_download_url":"https://github.com/test/demo/releases/download/v%s/Demo.exe"}]}`, version, version, version)), nil
		}
		return catalogReply(binary), nil
	})
	app, err := s.CreateApp(ctx, appcatalog.CreateAppInput{GitHubURL: "https://github.com/test/demo", Category: "Tools"})
	require.NoError(t, err)
	src := detectCatalogSource(*app)
	key := catalogKey(*app, src)
	check := func() CatalogEntry {
		require.NoError(t, s.QueueCheck(ctx, app.ID))
		require.NoError(t, s.checkCatalogApp(ctx, key, src))
		items, err := s.Entries(ctx, true)
		require.NoError(t, err)
		require.Len(t, items, 1)
		return items[0]
	}
	first := check()
	require.Empty(t, first.UpdateError)
	require.Len(t, first.Downloads, 1)
	require.NotNil(t, first.DownloadCount)
	require.Zero(t, *first.DownloadCount)
	_, err = s.Download(ctx, app.ID, "unknown-slot")
	require.Error(t, err)
	slot := first.Downloads[0].Slot
	url, err := s.Download(ctx, app.ID, slot)
	require.NoError(t, err)
	require.Contains(t, url, "/apps/app-catalog/")
	admin, err := s.Entries(ctx, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, *admin[0].DownloadCount)
	original := strings.TrimPrefix(url, "https://cdn.example.org")
	_, err = db.Exec("UPDATE r2_uploads SET finished_at=now()-interval '2 days' WHERE owner_id=$1", "app:"+key)
	require.NoError(t, err)
	r2.cleanUploads(ctx)
	require.Equal(t, first.Downloads, check().Downloads)
	require.EqualValues(t, 1, puts.Load())
	require.Error(t, r2.Remove(ctx, account))
	version = "2.0.0"
	assertRetained := func() {
		item := check()
		require.NotEmpty(t, item.UpdateError)
		require.Equal(t, first.Downloads, item.Downloads)
		r2.cleanUploads(ctx)
		link, err := s.Download(ctx, app.ID, slot)
		require.NoError(t, err)
		require.Equal(t, url, link)
		_, ok := objects.Load(original)
		require.True(t, ok)
	}
	binary = "<html>"
	assertRetained()
	binary = "MZnext"
	expire.Store(true)
	assertRetained()
	expire.Store(false)
	failUpload.Store(true)
	assertRetained()
	failUpload.Store(false)
	failHead.Store(true)
	assertRetained()
	failHead.Store(false)
	next := check()
	require.Empty(t, next.UpdateError)
	require.Len(t, next.Downloads, 1)
	require.Equal(t, "v2.0.0", next.Downloads[0].Version)
	newURL, err := s.Download(ctx, app.ID, slot)
	require.NoError(t, err)
	require.NotEqual(t, url, newURL)
	_, ok := objects.Load(original)
	require.True(t, ok)
	r2.cleanUploads(ctx)
	_, ok = objects.Load(original)
	require.False(t, ok)
	stored, ok := objects.Load(strings.TrimPrefix(newURL, "https://cdn.example.org"))
	require.True(t, ok)
	require.Equal(t, "MZnext", stored)
	public, err := s.Entries(ctx, false)
	require.NoError(t, err)
	require.Empty(t, public[0].UpdateSource)
	data, err := json.Marshal(public)
	require.NoError(t, err)
	require.NotContains(t, string(data), "download_count")
	require.Equal(t, next.Downloads, public[0].Downloads)
	// One initial link, four retained installers and one new version.
	admin, err = s.Entries(ctx, true)
	require.NoError(t, err)
	require.EqualValues(t, 6, *admin[0].DownloadCount)
	const parallel = 6
	results := make(chan error, parallel)
	for range parallel {
		go func() {
			_, err := s.Download(ctx, app.ID, slot)
			results <- err
		}()
	}
	for range parallel {
		require.NoError(t, <-results)
	}
	admin, err = s.Entries(ctx, true)
	require.NoError(t, err)
	require.EqualValues(t, 6+parallel, *admin[0].DownloadCount)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec("LOCK TABLE app_catalog_download_counts IN ACCESS EXCLUSIVE MODE")
	require.NoError(t, err)
	link, err := s.Download(ctx, app.ID, slot)
	require.NoError(t, err)
	require.Equal(t, newURL, link)
	publicCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, err = s.Entries(publicCtx, false)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	require.NoError(t, s.DeleteApp(ctx, app.ID))
	r2.cleanUploads(ctx)
	_, ok = objects.Load(strings.TrimPrefix(newURL, "https://cdn.example.org"))
	require.True(t, ok)
}
