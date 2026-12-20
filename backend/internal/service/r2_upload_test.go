//go:build unit

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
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
	ctx := context.Background()
	var deleted, aborted, completed atomic.Int32
	var failDelete atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		assert.NotEmpty(t, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case r.Method == "POST" && q.Has("uploads"):
			fmt.Fprint(w, `<InitiateMultipartUploadResult><UploadId>part-session</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == "GET" && q.Has("uploadId"):
			fmt.Fprint(w, `<ListPartsResult><Part><PartNumber>1</PartNumber><ETag>part-hash</ETag><Size>4</Size></Part></ListPartsResult>`)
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
	require.NoError(t, s.SetSettings(ctx, 5, nil, &retention))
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
}
