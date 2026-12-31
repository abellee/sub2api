package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"path"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
)

const r2MaxParts = 1000

// Keep all parts in one ListParts response, even for large accounts.
func r2PartSize(size int64) int64 {
	const standard = 64 << 20
	if size <= standard*r2MaxParts {
		return standard
	}
	return (size + r2MaxParts - 1) / r2MaxParts
}

var (
	errR2Transfer = infraerrors.ServiceUnavailable("R2_TRANSFER", "R2 上传失败，请检查 S3 密钥和桶权限")
	errR2Space    = infraerrors.Conflict("R2_SPACE", "可用空间不足或暂无完整的容量数据")
	errR2Expired  = infraerrors.Conflict("R2_EXPIRED", "上传已失效或已结束")
)

type R2UploadRequest struct {
	ContentType string `json:"-"`
	Account     string `json:"account_id"`
	Bucket      string `json:"bucket"`
	Region      string `json:"jurisdiction"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
}
type R2Ticket struct {
	expires     time.Time
	ExpiresIn   int64    `json:"expires_in,omitempty"`
	DownloadURL string   `json:"download_url,omitempty"`
	ID          string   `json:"id"`
	PartSize    int64    `json:"part_size"`
	URLs        []string `json:"urls"`
}
type r2Job struct {
	id, owner, account, bucket, region, key, upload string
	size                                            int64
	expires                                         time.Time
}

// The public API returns a single PUT URL, including for videos larger than 64 MiB.
func (j r2Job) partSize() int64 {
	if strings.HasPrefix(j.owner, "api:") {
		return j.size
	}
	return r2PartSize(j.size)
}

func (s *R2BucketService) storage(ctx context.Context, j r2Job) (*s3.Client, string, error) {
	c, err := s.credential(ctx, j.account)
	if err != nil {
		return nil, "", errR2Config
	}
	raw, err := s.encryptor.Decrypt(c.EncryptedAccess)
	var access R2Access
	if err != nil || json.Unmarshal([]byte(raw), &access) != nil {
		return nil, "", errR2Config
	}
	endpoint := c.S3API
	if j.region != "default" {
		endpoint = strings.Replace(endpoint, ".r2.", "."+j.region+".r2.", 1)
	}
	client := s3.New(s3.Options{BaseEndpoint: &endpoint, UsePathStyle: true, Region: "auto", HTTPClient: s.client,
		Credentials: credentials.NewStaticCredentialsProvider(access.AppKey, access.Secret, ""), RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired})
	return client, strings.ReplaceAll(c.Endpoint, "{bucket}", j.bucket), nil
}

// All buckets under an account draw from one allowance. Prefer the least used
// bucket when accounts have the same remaining capacity.
func chooseR2(capacity int64, snap R2Snapshot, req R2UploadRequest) (R2Bucket, int64) {
	var chosen R2Bucket
	smallest := capacity + 1
	free := capacity
	if u := snap.AccountUsage; u != nil {
		free -= int64(u.Payload + u.Metadata)
	}
	for _, b := range snap.Buckets {
		// With only account metrics, compare pending reservations within the account.
		used := b.Reserved
		if snap.AccountUsage == nil {
			if b.Usage == nil {
				return R2Bucket{}, 0
			}
			used += int64(b.Usage.Payload + b.Usage.Metadata)
		}
		free -= used
		if req.Bucket != "" && (req.Bucket != b.Name || req.Region != b.Jurisdiction) {
			continue
		}
		if used < smallest {
			chosen = b
			smallest = used
		}
	}
	return chosen, free
}

func (s *R2BucketService) reserve(ctx context.Context, j *r2Job, req R2UploadRequest, removeAt *time.Time, settings R2Settings, apiUser *int64) error {
	accounts, err := s.Accounts(ctx)
	if err != nil {
		return err
	}
	stale := time.Duration(settings.Minutes+1) * time.Minute
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The transaction only covers choosing a bucket and reserving space, never network I/O.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(728153021)"); err != nil {
		return err
	}
	if apiUser != nil {
		if err := settings.API.reserve(ctx, tx, *apiUser, j.size); err != nil {
			return err
		}
	} else if grant, ok := strings.CutPrefix(j.owner, "mcp:"); ok {
		// Count actual transfers across this user's MCP grants under the same
		// lock as the reservation. Waiting for approval does not use a slot.
		var active int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM r2_uploads
            WHERE finished_at IS NULL AND expires_at>statement_timestamp()
            AND owner_id IN (SELECT 'mcp:'||id FROM mcp_oauth_grants
                WHERE user_id=(SELECT user_id FROM mcp_oauth_grants WHERE id=$1))`, grant).Scan(&active)
		if err != nil {
			return err
		}
		if active >= settings.API.Concurrency {
			return infraerrors.TooManyRequests("UPLOAD_CONCURRENCY", "请先完成或取消正在上传的文件")
		}
	}
	var best int64
	for _, a := range accounts {
		if !a.Configured || (req.Account != "" && req.Account != a.AccountID) {
			continue
		}
		snap, err := r2Snapshot(ctx, tx, a.AccountID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if time.Since(snap.CheckedAt) > stale {
			continue
		}
		b, free := chooseR2(a.Capacity, snap, req)
		if b.Name != "" && free >= j.size && free > best {
			j.account, j.bucket, j.region, best = a.AccountID, b.Name, b.Jurisdiction, free
		}
	}
	if j.account == "" {
		return errR2Space
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO r2_uploads(id,owner_id,account_id,jurisdiction,bucket,object_key,bytes,expires_at,delete_at,api_user_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, j.id, j.owner, j.account, j.region, j.bucket, j.key, j.size, j.expires, removeAt, apiUser)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *R2BucketService) BeginUpload(ctx context.Context, owner, id string, req R2UploadRequest, removeAt *time.Time) (*R2Ticket, error) {
	if req.Size <= 0 || req.Size > r2MaxParts*(5<<30) {
		return nil, errR2Space
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return s.beginUpload(ctx, owner, id, req, removeAt, settings, nil)
}

func (s *R2BucketService) beginUpload(ctx context.Context, owner, id string, req R2UploadRequest, removeAt *time.Time, settings R2Settings, apiUser *int64) (*R2Ticket, error) {
	j := r2Job{id: id, owner: owner, size: req.Size, expires: time.Now().Add(30 * time.Minute)}
	if apiUser != nil {
		j.key = "api/" + uuid.NewString()
		j.expires = time.Now().Add(time.Duration(settings.API.UploadMinutes) * time.Minute)
	} else if strings.HasPrefix(owner, "media:") {
		j.key = "media/" + uuid.NewString() + "/video" + path.Ext(req.Name)
	} else if removeAt != nil {
		j.key = "mcp/" + uuid.NewString()
		j.expires = minTimeR2(*removeAt, time.Now().Add(5*time.Minute))
	} else {
		name := path.Base(strings.ReplaceAll(req.Name, string(rune(92)), "/"))
		if name == "." || name == ".." || len(name) > 512 || req.Account == "" || req.Bucket == "" {
			return nil, errR2Config
		}
		j.key = "uploads/" + uuid.NewString() + "/" + name
	}
	if err := s.reserve(ctx, &j, req, removeAt, settings, apiUser); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = s.abort(cleanup, j)
		}
	}()
	client, _, err := s.storage(ctx, j)
	if err != nil {
		return nil, err
	}
	contentType := "application/octet-stream"
	if (removeAt != nil || strings.HasPrefix(owner, "media:")) && req.ContentType != "" {
		contentType = req.ContentType
	}
	init, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &j.bucket, Key: &j.key, ContentType: aws.String(contentType)})
	if err != nil || init.UploadId == nil {
		return nil, errR2Transfer
	}
	j.upload = *init.UploadId
	if _, err = s.db.ExecContext(ctx, "UPDATE r2_uploads SET multipart_id=$2 WHERE id=$1", id, j.upload); err != nil {
		return nil, err
	}
	ticket := &R2Ticket{ID: id, expires: j.expires, PartSize: j.partSize()}
	presign := s3.NewPresignClient(client)
	for left := j.size; left > 0; left -= ticket.PartSize {
		signed, err := presign.PresignUploadPart(ctx, &s3.UploadPartInput{Bucket: &j.bucket, Key: &j.key, UploadId: &j.upload, PartNumber: aws.Int32(int32(len(ticket.URLs) + 1)), ContentLength: aws.Int64(min(left, ticket.PartSize))}, s3.WithPresignExpires(time.Until(j.expires)))
		if err != nil || !strings.Contains(strings.ToLower(signed.URL), "content-length") || signed.SignedHeader.Get("Content-Length") == "0" {
			return nil, errR2Transfer
		}
		ticket.URLs = append(ticket.URLs, signed.URL)
	}
	if strings.HasPrefix(owner, "mcp:") {
		ticket.ExpiresIn = int64(time.Until(j.expires) / time.Second)
	}
	ok = true
	return ticket, nil
}
func minTimeR2(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

const r2JobFields = "id,owner_id,account_id,bucket,jurisdiction,object_key,multipart_id,bytes,expires_at"

func (j *r2Job) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&j.id, &j.owner, &j.account, &j.bucket, &j.region, &j.key, &j.upload, &j.size, &j.expires)
}
func (s *R2BucketService) abort(ctx context.Context, j r2Job) error {
	// A staged installer uses a single PUT, which can have succeeded before a crash.
	if strings.HasPrefix(j.key, "app-catalog/") {
		client, _, err := s.storage(ctx, j)
		if err != nil {
			return err
		}
		return s.deleteObject(ctx, client, j)
	}
	if j.upload != "" {
		client, _, err := s.storage(ctx, j)
		if err != nil {
			return err
		}
		_, err = client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: &j.bucket, Key: &j.key, UploadId: &j.upload})
		var api smithy.APIError
		if err != nil {
			if !errors.As(err, &api) || api.ErrorCode() != "NoSuchUpload" {
				return errR2Transfer
			}
			// Completion may have reached R2 even if its response was lost.
			if strings.HasPrefix(j.key, "api/") {
				return s.deleteObject(ctx, client, j)
			}
		}
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM r2_uploads WHERE id=$1 AND finished_at IS NULL", j.id)
	return err
}

// Completing the multipart upload invalidates every signed part URL at R2.
func (s *R2BucketService) EndUpload(ctx context.Context, owner, id string, cancel bool) (string, error) {
	var j r2Job
	if j.scan(s.db.QueryRowContext(ctx, "SELECT "+r2JobFields+" FROM r2_uploads WHERE id=$1 AND owner_id=$2 AND finished_at IS NULL AND multipart_id<>'' AND expires_at>now()", id, owner)) != nil {
		return "", errR2Expired
	}
	if cancel {
		return "", s.abort(ctx, j)
	}
	client, endpoint, err := s.storage(ctx, j)
	if err != nil {
		return "", err
	}
	retention := 0
	if strings.HasPrefix(owner, "admin:") {
		settings, err := s.Settings(ctx)
		if err != nil {
			return "", err
		}
		retention = settings.RetentionMinutes
	}
	if err := s.completeUpload(ctx, client, j, retention); err != nil {
		return "", err
	}
	if strings.HasPrefix(owner, "mcp:") {
		return "", nil
	}
	return r2DownloadLink(ctx, client, endpoint, j, retention)
}

func (s *R2BucketService) completeUpload(ctx context.Context, client *s3.Client, j r2Job, retention int) error {
	result, err := client.ListParts(ctx, &s3.ListPartsInput{Bucket: &j.bucket, Key: &j.key, UploadId: &j.upload})
	partSize := j.partSize()
	if err != nil || len(result.Parts) != int((j.size+partSize-1)/partSize) {
		return errR2Transfer
	}
	var parts []types.CompletedPart
	for i, p := range result.Parts {
		if aws.ToInt32(p.PartNumber) != int32(i+1) || aws.ToInt64(p.Size) != min(j.size-int64(i)*partSize, partSize) || p.ETag == nil {
			return errR2Transfer
		}
		parts = append(parts, types.CompletedPart{PartNumber: p.PartNumber, ETag: p.ETag})
	}
	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: &j.bucket, Key: &j.key, UploadId: &j.upload, MultipartUpload: &types.CompletedMultipartUpload{Parts: parts}})
	if err != nil {
		return errR2Transfer
	}
	final, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if _, err = s.db.ExecContext(final, `UPDATE r2_uploads SET finished_at=now(), multipart_id='', retry_at=NULL,
   delete_at=COALESCE(delete_at,now()+NULLIF($2::integer,0)*interval '1 minute') WHERE id=$1`, j.id, retention); err != nil {
		return err
	}
	return nil
}

func r2DownloadLink(ctx context.Context, client *s3.Client, endpoint string, j r2Job, retention int) (string, error) {
	if endpoint != "" {
		return endpoint + (&url.URL{Path: "/" + j.key}).EscapedPath(), nil
	}
	ttl := time.Hour
	if strings.HasPrefix(j.owner, "media:") {
		ttl = 7 * 24 * time.Hour
	}
	if retention > 0 {
		ttl = min(ttl, time.Duration(retention)*time.Minute)
	}
	link, err := s3.NewPresignClient(client).PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &j.bucket, Key: &j.key}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", errR2Transfer
	}
	return link.URL, nil
}

// ReferenceURL grants the provider read access to a single finished object, never past its retention window.
func (s *R2BucketService) ReferenceURL(ctx context.Context, grant, id string) (string, error) {
	link, err := s.temporaryURL(ctx, "mcp:"+grant, id)
	if err != nil {
		return "", err
	}
	return link.URL, nil
}

func (s *R2BucketService) temporaryURL(ctx context.Context, owner, id string) (*R2TemporaryURL, error) {
	var j r2Job
	if err := j.scan(s.db.QueryRowContext(ctx, "SELECT id,owner_id,account_id,bucket,jurisdiction,object_key,multipart_id,bytes,delete_at FROM r2_uploads WHERE id=$1 AND owner_id=$2 AND finished_at IS NOT NULL AND delete_at>now() AND retry_at IS NULL", id, owner)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errR2Expired
		}
		return nil, err
	}
	client, _, err := s.storage(ctx, j)
	if err != nil {
		return nil, err
	}
	// R2 accepts at most seven days per signature. Longer-lived assets get
	// a fresh URL on each use, without changing the stored deletion date.
	ttl := min(time.Until(j.expires).Truncate(time.Second), 7*24*time.Hour)
	if ttl < time.Second {
		return nil, errR2Expired
	}
	link, err := s3.NewPresignClient(client).PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &j.bucket, Key: &j.key}, s3.WithPresignExpires(ttl))
	if err != nil {
		return nil, errR2Transfer
	}
	return &R2TemporaryURL{URL: link.URL, ExpiresIn: int64(ttl / time.Second)}, nil
}

// Claim a bounded batch in one statement. The lease also moves failed requests
// behind other due jobs, without extending a reference's lifetime.
const r2ClaimDue = `WITH due AS (
 SELECT id FROM r2_uploads
 WHERE COALESCE(retry_at, CASE WHEN finished_at IS NULL THEN expires_at ELSE delete_at END) <= now()
 AND (api_user_id IS NULL OR (CASE WHEN finished_at IS NULL THEN expires_at ELSE delete_at END)<=now())
 ORDER BY COALESCE(retry_at, CASE WHEN finished_at IS NULL THEN expires_at ELSE delete_at END)
 LIMIT 100 FOR UPDATE SKIP LOCKED
)
UPDATE r2_uploads SET retry_at=now()+interval '1 minute'
WHERE id IN (SELECT id FROM due)
RETURNING id,account_id,jurisdiction,bucket,object_key,multipart_id,finished_at IS NOT NULL`

func (s *R2BucketService) cleanUploads(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM r2_api_upload_issues WHERE issued_at<=now()-interval '1 minute'"); err != nil {
		slog.Warn("R2 upload rate cleanup failed")
	}
	// Only discard the temporary accounting records of permanent uploads.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM r2_uploads WHERE id IN (
 SELECT id FROM r2_uploads WHERE delete_at IS NULL AND owner_id NOT LIKE 'media:%' AND owner_id NOT LIKE 'app:%' AND finished_at < now()-interval '24 hours'
 ORDER BY finished_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
		slog.Warn("R2 accounting cleanup failed")
	}
	rows, err := s.db.QueryContext(ctx, r2ClaimDue)
	if err != nil {
		slog.Warn("R2 cleanup query failed")
		return
	}
	type job struct {
		r2Job
		finished bool
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.id, &j.account, &j.region, &j.bucket, &j.key, &j.upload, &j.finished); err != nil {
			slog.Warn("R2 cleanup record unreadable")
			continue
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if rows.Err() != nil {
		slog.Warn("R2 cleanup batch incomplete")
	}
	clients := make(map[[2]string]*s3.Client)
	failed := 0
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		if !j.finished {
			if err := s.abort(ctx, j.r2Job); err != nil {
				failed++
			}
			continue
		}
		k := [2]string{j.account, j.region}
		client, ok := clients[k]
		if !ok {
			client, _, _ = s.storage(ctx, j.r2Job)
			clients[k] = client
		}
		if client == nil {
			failed++
			continue
		}
		if err := s.deleteObject(ctx, client, j.r2Job); err != nil {
			failed++
		}
	}
	if failed > 0 {
		slog.Warn("R2 cleanup will retry failed jobs", "count", failed)
	}
}
