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
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestR2SharedCapacity(t *testing.T) {
	snap := R2Snapshot{Buckets: []R2Bucket{{Name: "main", Usage: &R2Usage{Payload: 6_000_000_000, Metadata: 100}}, {Name: "second", Usage: &R2Usage{Payload: 1_000_000_000}, Reserved: 50}}}
	b, free := chooseR2(R2DefaultCapacity, snap, R2UploadRequest{})
	require.Equal(t, "second", b.Name)
	require.EqualValues(t, 2999999850, free)
	b, free = chooseR2(20_000_000_000, snap, R2UploadRequest{Bucket: "main"})
	require.Equal(t, "main", b.Name)
	require.EqualValues(t, 12_999_999_850, free)
	_, free = chooseR2(5_000_000_000, snap, R2UploadRequest{})
	require.Negative(t, free)
	snap.Buckets[0].Usage = nil
	b, _ = chooseR2(R2DefaultCapacity, snap, R2UploadRequest{})
	require.Empty(t, b.Name)
}

func TestR2LargeUploadPartSize(t *testing.T) {
	require.EqualValues(t, 64<<20, r2PartSize(R2DefaultCapacity+1))
	const size = 100_000_000_001
	part := r2PartSize(size)
	require.EqualValues(t, 1000, (size+part-1)/part)
}

func TestR2PostgresDirectUpload(t *testing.T) {
	port := os.Getenv("R2_TEST_PG_PORT")
	if port == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := sql.Open("postgres", "postgres://postgres@127.0.0.1:"+port+"/r2_test?sslmode=disable&connect_timeout=3")
	require.NoError(t, err)
	defer db.Close()
	mig, err := os.ReadFile("../../migrations/295_r2_direct_uploads.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(mig))
	require.NoError(t, err)
	retentionIndex, err := os.ReadFile("../../migrations/296_r2_cleanup.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(retentionIndex))
	require.NoError(t, err)
	accountMetrics, err := os.ReadFile("../../migrations/297_r2_account_usage.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(accountMetrics))
	require.NoError(t, err)
	apiMigration, err := os.ReadFile("../../migrations/315_r2_api_uploads.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(apiMigration))
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE mcp_oauth_grants(id text PRIMARY KEY, user_id bigint);
        INSERT INTO mcp_oauth_grants VALUES ('grant-2',2),('grant-2b',2)`)
	require.NoError(t, err)
	ctx := context.Background()
	var deleted, aborted, completed atomic.Int32
	var failDelete atomic.Bool
	var uploaded sync.Map
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method == "PUT" {
			assert.Empty(t, r.Header.Get("Authorization"))
			assert.Equal(t, "1", q.Get("partNumber"))
			size, err := io.Copy(io.Discard, r.Body)
			assert.NoError(t, err)
			assert.Equal(t, r.ContentLength, size)
			uploaded.Store(r.URL.Path, size)
			assert.Contains(t, q.Get("X-Amz-SignedHeaders"), "content-length")
			assert.NotEmpty(t, q.Get("X-Amz-Signature"))
			w.WriteHeader(200)
			return
		}
		assert.NotEmpty(t, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case r.Method == "POST" && q.Has("uploads"):
			fmt.Fprint(w, `<InitiateMultipartUploadResult><UploadId>part-session</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == "GET" && q.Has("uploadId"):
			size := int64(4)
			if strings.Contains(r.URL.Path, "/api/") {
				sent, ok := uploaded.Load(r.URL.Path)
				if !ok {
					fmt.Fprint(w, `<ListPartsResult/>`)
					return
				}
				size = sent.(int64)
			}
			fmt.Fprintf(w, `<ListPartsResult><Part><PartNumber>1</PartNumber><ETag>part-hash</ETag><Size>%d</Size></Part></ListPartsResult>`, size)
		case r.Method == "POST" && q.Has("uploadId"):
			completed.Add(1)
			fmt.Fprint(w, `<CompleteMultipartUploadResult><ETag>done</ETag></CompleteMultipartUploadResult>`)
		case r.Method == "DELETE":
			if q.Has("uploadId") {
				aborted.Add(1)
			} else {
				if failDelete.Swap(false) {
					w.WriteHeader(403)
					return
				}
				deleted.Add(1)
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected file transfer via backend")
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	repo := r2TestRepo{newMockSettingRepo()}
	s := NewR2BucketService(repo, reversibleEncryptor{}, &config.Config{}, db)
	suffix := fmt.Sprint(time.Now().UnixNano())
	for i, id := range []string{"small" + suffix, "large" + suffix} {
		cred := r2Credential{R2Account: R2Account{AccountID: id, S3API: server.URL, Configured: true, Endpoint: "https://files.example.org/{bucket}"}, EncryptedAccess: `enc:{"app_key":"user","secret_app_key":"private"}`}
		cred.Capacity = R2DefaultCapacity * int64(i+1)
		data, _ := json.Marshal(cred)
		repo.data[R2AccountPrefix+id] = string(data)
		// Both can fit the file. The second account has more used and more free.
		usage := &R2Usage{Payload: uint64(cred.Capacity - 6 - int64(i)*3), MeasuredAt: time.Now().Add(-time.Minute).Format(time.RFC3339)}
		snap := R2Snapshot{Buckets: []R2Bucket{{Name: "images", Jurisdiction: "default", Usage: usage}}}
		if i == 1 {
			snap.Buckets[0].Usage = nil
			snap.Buckets = append(snap.Buckets, R2Bucket{Name: "videos", Jurisdiction: "default"})
			snap.AccountUsage = usage
		}
		require.NoError(t, s.storeSnapshot(ctx, id, snap))
	}
	defer db.Exec("DELETE FROM r2_uploads WHERE account_id=$1", "large"+suffix)
	req := R2UploadRequest{Size: 4}
	until := time.Now().Add(time.Minute)
	ticket, err := s.BeginUpload(ctx, "mcp:grant-2", suffix, req, &until)
	require.NoError(t, err)
	require.Len(t, ticket.URLs, 1)
	var selected string
	require.NoError(t, db.QueryRow("SELECT account_id FROM r2_uploads WHERE id=$1", suffix).Scan(&selected))
	require.Equal(t, "large"+suffix, selected)
	u, err := url.Parse(ticket.URLs[0])
	require.NoError(t, err)
	require.Contains(t, u.Query().Get("X-Amz-SignedHeaders"), "content-length")
	require.Equal(t, "part-session", u.Query().Get("uploadId"))
	require.NotContains(t, u.String(), "private")
	_, err = s.EndUpload(ctx, "mcp:other", suffix, false)
	require.Error(t, err)
	_, err = s.EndUpload(ctx, "mcp:grant-2", suffix, false)
	require.NoError(t, err)
	_, err = s.EndUpload(ctx, "mcp:grant-2", suffix, false)
	require.Error(t, err)
	require.EqualValues(t, 1, completed.Load())
	readLink, err := s.ReferenceURL(ctx, "grant-2", suffix)
	require.NoError(t, err)
	signedURL, err := url.Parse(readLink)
	require.NoError(t, err)
	require.NotEmpty(t, signedURL.Query().Get("X-Amz-Signature"))
	ttl, err := strconv.Atoi(signedURL.Query().Get("X-Amz-Expires"))
	require.NoError(t, err)
	require.Positive(t, ttl)
	require.LessOrEqual(t, ttl, 60)
	_, err = db.Exec("UPDATE r2_uploads SET delete_at=now()+interval '30 days' WHERE id=$1", suffix)
	require.NoError(t, err)
	longLink, err := s.ReferenceURL(ctx, "grant-2", suffix)
	require.NoError(t, err)
	longURL, err := url.Parse(longLink)
	require.NoError(t, err)
	require.Equal(t, "604800", longURL.Query().Get("X-Amz-Expires"))
	_, err = s.ReferenceURL(ctx, "other", suffix)
	require.Error(t, err)
	req.Account = "large" + suffix
	req.Bucket = "images"
	req.Region = "default"
	req.Name = "photo name.png"
	type outcome struct {
		ticket *R2Ticket
		err    error
	}
	ch := make(chan outcome, 2)
	for _, n := range []string{"1", "2"} {
		go func() { ticket, err := s.BeginUpload(ctx, "admin:2", suffix+n, req, nil); ch <- outcome{ticket, err} }()
	}
	a, b := <-ch, <-ch
	if a.err != nil {
		a, b = b, a
	}
	require.NoError(t, a.err)
	require.ErrorIs(t, b.err, errR2Space)
	_, err = s.EndUpload(ctx, "admin:2", a.ticket.ID, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, aborted.Load())
	_, err = s.BeginUpload(ctx, "admin:2", suffix+"3", req, nil)
	require.NoError(t, err)
	link, err := s.EndUpload(ctx, "admin:2", suffix+"3", false)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(link, "https://files.example.org/images/uploads/"))
	require.Contains(t, link, "photo%20name.png")
	_, err = db.Exec("UPDATE r2_uploads SET delete_at=now() WHERE id=$1", suffix)
	require.NoError(t, err)
	s.cleanUploads(ctx)
	require.EqualValues(t, 1, deleted.Load())
	_, err = s.ReferenceURL(ctx, "grant-2", suffix)
	require.Error(t, err)

	// Existing permanent uploads are never retroactively scheduled for deletion.
	retention := 15
	require.NoError(t, s.SetSettings(ctx, 5, nil, &retention, nil))
	_, err = db.Exec("UPDATE r2_uploads SET finished_at=now()-interval '25 hours' WHERE id=$1", suffix+"3")
	require.NoError(t, err)
	s.cleanUploads(ctx)
	require.EqualValues(t, 1, deleted.Load())
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM r2_uploads WHERE id=$1", suffix+"3").Scan(&n))
	require.Zero(t, n)
	_, err = s.BeginUpload(ctx, "admin:2", suffix+"4", req, nil)
	require.NoError(t, err)
	_, err = s.EndUpload(ctx, "admin:2", suffix+"4", false)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow("SELECT extract(epoch FROM delete_at-finished_at)::int FROM r2_uploads WHERE id=$1", suffix+"4").Scan(&n))
	require.Equal(t, 900, n)
	s.cleanUploads(ctx)
	require.EqualValues(t, 1, deleted.Load())
	_, err = db.Exec("UPDATE r2_uploads SET delete_at=now() WHERE id=$1", suffix+"4")
	require.NoError(t, err)
	failDelete.Store(true)
	s.cleanUploads(ctx)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM r2_uploads WHERE id=$1 AND retry_at>now() AND delete_at<=now()", suffix+"4").Scan(&n))
	require.Equal(t, 1, n)
	_, err = db.Exec(`INSERT INTO r2_uploads(id,owner_id,account_id,jurisdiction,bucket,object_key,bytes,expires_at,finished_at,delete_at)
 SELECT $1::text||'batch'||i,'admin:2',$2,'default','images','uploads/'||i,4,now(),now(),now() FROM generate_series(1,101) i`, suffix, req.Account)
	require.NoError(t, err)
	s.cleanUploads(ctx)
	require.EqualValues(t, 101, deleted.Load())
	_, err = db.Exec("UPDATE r2_uploads SET retry_at=now() WHERE id=$1", suffix+"4")
	require.NoError(t, err)
	s.cleanUploads(ctx)
	require.EqualValues(t, 103, deleted.Load())

	// Media copies outlive the 24-hour accounting window, including private buckets.
	task := "mtask_" + suffix
	video, err := s.VideoArchive(ctx, "begin", 2, task, "f0000", 4, "video/mp4")
	require.NoError(t, err)
	require.Len(t, video.URLs, 1)
	require.Contains(t, video.URLs[0], "/media/")
	video, err = s.VideoArchive(ctx, "complete", 2, task, "f0000", 0, "")
	require.NoError(t, err)
	require.Contains(t, video.DownloadURL, "/video.mp4")
	_, err = db.Exec("UPDATE r2_uploads SET finished_at=now()-interval '25 hours', expires_at=now()-interval '1 day' WHERE id=$1", "media:"+task+":f0000")
	require.NoError(t, err)
	s.cleanUploads(ctx)
	restored, err := s.VideoArchive(ctx, "lookup", 2, task, "f0000", 0, "")
	require.NoError(t, err)
	require.Equal(t, video.DownloadURL, restored.DownloadURL)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS media_generation_files(user_id bigint,task_id text,file_id text,ready boolean,deleted_at timestamptz,download_url text)`)
	require.NoError(t, err)
	archiveMigration, err := os.ReadFile("../../migrations/303_media_video_archive.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(archiveMigration))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO media_generation_files(user_id,task_id,file_id,ready,upstream_url,download_url) VALUES (2,$1,'f0000',true,'https://source.example/file','https://old.example/?X-Amz-Signature=expired')`, task)
	require.NoError(t, err)
	for k, v := range repo.data {
		if strings.HasPrefix(k, R2AccountPrefix) {
			var cred r2Credential
			require.NoError(t, json.Unmarshal([]byte(v), &cred))
			cred.Endpoint = ""
			b, _ := json.Marshal(cred)
			repo.data[k] = string(b)
		}
	}
	s.refreshVideoLinks(ctx)
	var renewed string
	require.NoError(t, db.QueryRow("SELECT download_url FROM media_generation_files WHERE task_id=$1", task).Scan(&renewed))
	require.Contains(t, renewed, "X-Amz-Expires=604800")

	t.Run("API direct upload", func(t *testing.T) {
		// Leave enough space so the user quota is the only binding limit.
		for k, v := range repo.data {
			if strings.HasPrefix(k, R2AccountPrefix) {
				var cred r2Credential
				require.NoError(t, json.Unmarshal([]byte(v), &cred))
				cred.Capacity += 2 << 30
				cred.Endpoint = "https://public.example.org/{bucket}"
				raw, _ := json.Marshal(cred)
				repo.data[k] = string(raw)
			}
		}
		t.Run("MCP concurrent grants", func(t *testing.T) { testR2MCPConcurrency(t, s) })
		testR2APIUpload(t, s, &failDelete)
		t.Run("reference video", func(t *testing.T) { testR2ReferenceVideo(t, s) })
	})
}

func testR2MCPConcurrency(t *testing.T, s *R2BucketService) {
	ctx := context.Background()
	cfg := defaultR2APISettings()
	cfg.Concurrency = 2
	require.NoError(t, s.SetSettings(ctx, 5, nil, nil, &cfg))
	until := time.Now().Add(time.Hour)
	begin := func(owner, id string) error {
		_, err := s.BeginUpload(ctx, owner, id, R2UploadRequest{Size: 4}, &until)
		return err
	}
	type result struct {
		owner, id string
		err       error
	}
	out := make(chan result, 8)
	for i := range cap(out) {
		owner := []string{"mcp:grant-2", "mcp:grant-2b"}[i%2]
		id := fmt.Sprintf("mcp-batch-%d", i)
		go func() { out <- result{owner, id, begin(owner, id)} }()
	}
	var active []result
	for range cap(out) {
		got := <-out
		if got.err != nil {
			require.Equal(t, "UPLOAD_CONCURRENCY", infraerrors.Reason(got.err))
			continue
		}
		active = append(active, got)
	}
	require.Len(t, active, 2)
	_, err := s.EndUpload(ctx, active[0].owner, active[0].id, true)
	require.NoError(t, err)
	require.NoError(t, begin("mcp:grant-2", "mcp-next"))
	_, err = s.EndUpload(ctx, active[1].owner, active[1].id, false)
	require.NoError(t, err)
	require.NoError(t, begin("mcp:grant-2b", "mcp-last"))
	_, err = s.db.Exec("UPDATE r2_uploads SET expires_at=now() WHERE id='mcp-next'")
	require.NoError(t, err)
	require.NoError(t, begin("mcp:grant-2b", "mcp-after-expiry"))
}

func testR2APIUpload(t *testing.T, s *R2BucketService, failDelete *atomic.Bool) {
	ctx := context.Background()
	key := &APIKey{ID: 11, UserID: 2, User: &User{ID: 2, Balance: 1}}
	other := &APIKey{ID: 12, UserID: 2, User: key.User}
	defer s.db.Exec("DELETE FROM r2_api_upload_issues WHERE user_id=2")
	defer s.db.Exec("DELETE FROM r2_uploads WHERE api_user_id=2")
	cfg := defaultR2APISettings()
	cfg.Enabled = true
	cfg.Concurrency = 1
	cfg.MaxMiB = 1
	cfg.QuotaMiB = 1
	cfg.PerMinute = 2
	require.NoError(t, s.SetSettings(ctx, 5, nil, nil, &cfg))
	type result struct {
		key    *APIKey
		ticket *R2APITicket
		err    error
	}
	out := make(chan result, 8)
	for i := 0; i < 8; i++ {
		k := []*APIKey{key, other}[i%2]
		go func() {
			ticket, err := s.BeginAPIUpload(ctx, k, 4, "image/png")
			out <- result{k, ticket, err}
		}()
	}
	var first *R2APITicket
	for i := 0; i < 8; i++ {
		got := <-out
		if got.err != nil {
			require.Equal(t, "UPLOAD_CONCURRENCY", infraerrors.Reason(got.err))
			continue
		}
		require.Nil(t, first)
		first = got.ticket
		if got.key.ID != key.ID {
			key, other = other, key
		}
	}
	require.NotNil(t, first)
	require.Contains(t, first.URL, "/api/")
	require.Positive(t, first.ExpiresIn)
	require.LessOrEqual(t, first.ExpiresIn, int64(300))
	_, err := s.EndAPIUpload(ctx, other, first.ID, false)
	require.ErrorIs(t, err, errR2Expired)
	_, err = s.EndAPIUpload(ctx, other, first.ID, true)
	require.ErrorIs(t, err, errR2Expired)
	put, err := http.NewRequest("PUT", first.URL, strings.NewReader("test"))
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(put)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	link, err := s.EndAPIUpload(ctx, key, first.ID, false)
	require.NoError(t, err)
	require.Contains(t, link.URL, "X-Amz-Signature")
	require.NotContains(t, link.URL, "public.example.org")
	require.InDelta(t, 3600, link.ExpiresIn, 10)
	retry, err := s.EndAPIUpload(ctx, key, first.ID, false)
	require.NoError(t, err)
	require.LessOrEqual(t, retry.ExpiresIn, link.ExpiresIn)
	_, err = s.EndAPIUpload(ctx, other, first.ID, false)
	require.ErrorIs(t, err, errR2Expired)
	failDelete.Store(true)
	_, err = s.EndAPIUpload(ctx, key, first.ID, true)
	require.ErrorIs(t, err, errR2Transfer)
	_, err = s.BeginAPIUpload(ctx, other, 1<<20, "image/webp")
	require.Equal(t, "UPLOAD_QUOTA", infraerrors.Reason(err))
	_, err = s.EndAPIUpload(ctx, key, first.ID, true)
	require.NoError(t, err)
	_, err = s.EndAPIUpload(ctx, key, first.ID, false)
	require.ErrorIs(t, err, errR2Expired)
	second, err := s.BeginAPIUpload(ctx, other, 1<<20, "image/webp")
	require.NoError(t, err)
	_, err = s.EndAPIUpload(ctx, other, second.ID, true)
	require.NoError(t, err)
	_, err = s.BeginAPIUpload(ctx, key, 4, "image/jpeg")
	require.Equal(t, "UPLOAD_RATE", infraerrors.Reason(err))
	_, err = s.db.Exec("UPDATE r2_api_upload_issues SET issued_at=now()-interval '61 seconds' WHERE user_id=2")
	require.NoError(t, err)
	third, err := s.BeginAPIUpload(ctx, key, 4, "image/jpeg")
	require.NoError(t, err)
	_, err = s.db.Exec("UPDATE r2_uploads SET expires_at=now() WHERE id=$1", third.ID)
	require.NoError(t, err)
	_, err = s.EndAPIUpload(ctx, key, third.ID, false)
	require.ErrorIs(t, err, errR2Expired)
	s.cleanUploads(ctx)
	var count int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM r2_uploads WHERE api_user_id=2").Scan(&count))
	require.Zero(t, count)
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM r2_api_upload_issues WHERE user_id=2").Scan(&count))
	require.Equal(t, 1, count)
}

func testR2ReferenceVideo(t *testing.T, s *R2BucketService) {
	ctx := context.Background()
	defer s.db.Exec("DELETE FROM r2_api_upload_issues WHERE user_id=2")
	defer s.db.Exec("DELETE FROM r2_uploads WHERE api_user_id=2")
	key := &APIKey{ID: 11, UserID: 2, User: &User{ID: 2, Balance: 1}}
	cfg := defaultR2APISettings()
	cfg.Enabled = true
	require.NoError(t, s.SetSettings(ctx, 5, nil, nil, &cfg))
	const size = 100 << 20
	require.EqualValues(t, 64<<20, (r2Job{owner: "mcp:grant-2", size: size}).partSize())
	ticket, err := s.BeginAPIUpload(ctx, key, size, "video/mp4")
	require.NoError(t, err)
	require.InDelta(t, 300, ticket.ExpiresIn, 10)
	// Send the full request body without allocating the entire video in memory.
	block := strings.Repeat("x", 1<<20)
	chunks := make([]io.Reader, 100)
	for i := range chunks {
		chunks[i] = strings.NewReader(block)
	}
	put, err := http.NewRequest("PUT", ticket.URL, io.MultiReader(chunks...))
	require.NoError(t, err)
	put.ContentLength = size
	resp, err := http.DefaultClient.Do(put)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	link, err := s.EndAPIUpload(ctx, key, ticket.ID, false)
	require.NoError(t, err)
	require.InDelta(t, 3600, link.ExpiresIn, 15)
	require.Contains(t, link.URL, "X-Amz-Signature")
	// Another key's existing images and the finished video share 1 GiB.
	_, err = s.db.Exec(`INSERT INTO r2_uploads(id,owner_id,account_id,jurisdiction,bucket,object_key,bytes,expires_at,finished_at,delete_at,api_user_id)
 SELECT 'img-'||n,'api:2:12',account_id,jurisdiction,bucket,'api/img-'||n,98*1048576,now(),now(),now()+interval '1 hour',2
 FROM r2_uploads CROSS JOIN generate_series(1,9) n WHERE id=$1`, ticket.ID)
	require.NoError(t, err)
	_, err = s.BeginAPIUpload(ctx, key, 42<<20+1, "image/jpeg")
	require.Equal(t, "UPLOAD_QUOTA", infraerrors.Reason(err))
	image, err := s.BeginAPIUpload(ctx, key, 42<<20, "image/jpeg")
	require.NoError(t, err)
	_, err = s.EndAPIUpload(ctx, key, image.ID, true)
	require.NoError(t, err)
	_, err = s.EndAPIUpload(ctx, key, ticket.ID, true)
	require.NoError(t, err)
	for _, mime := range []string{"video/webm", "video/quicktime"} {
		ticket, err = s.BeginAPIUpload(ctx, key, size, mime)
		require.NoError(t, err)
		_, err = s.EndAPIUpload(ctx, key, ticket.ID, true)
		require.NoError(t, err)
	}
}
