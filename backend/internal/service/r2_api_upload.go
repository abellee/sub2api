package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

type R2APISettings struct {
	Enabled          bool    `json:"enabled"`
	MaxMiB           int64   `json:"max_mib"`
	Concurrency      int     `json:"concurrency"`
	PerMinute        int     `json:"per_minute"`
	QuotaMiB         int64   `json:"quota_mib"`
	UploadMinutes    int     `json:"upload_minutes"`
	RetentionMinutes int     `json:"retention_minutes"`
	MinBalance       float64 `json:"min_balance"`
}

func defaultR2APISettings() R2APISettings {
	return R2APISettings{MaxMiB: 100, Concurrency: 3, PerMinute: 10, QuotaMiB: 1024, UploadMinutes: 5, RetentionMinutes: 60}
}

func (a R2APISettings) validate() error {
	// The API returns exactly one signed part and one temporary read link.
	if a.MaxMiB < 1 || a.MaxMiB > 100 || a.QuotaMiB < a.MaxMiB || a.QuotaMiB > 1<<30 ||
		a.Concurrency < 1 || a.PerMinute < 1 || a.UploadMinutes < 1 || a.UploadMinutes > 60 ||
		a.RetentionMinutes < a.UploadMinutes || a.RetentionMinutes > 10080 || a.MinBalance < 0 {
		return infraerrors.BadRequest("R2_API_SETTINGS", "请检查直传限制，用户空间不能小于单文件上限，保留时间不能短于上传时限")
	}
	return nil
}

// The account capacity lock also serializes user reservations across API keys and servers.
func (a R2APISettings) reserve(ctx context.Context, tx *sql.Tx, userID, size int64) error {
	var active, issued int
	var used int64
	err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE finished_at IS NULL),COALESCE(sum(bytes),0),
 (SELECT count(*) FROM r2_api_upload_issues WHERE user_id=$1 AND issued_at>statement_timestamp()-interval '1 minute')
 FROM r2_uploads WHERE api_user_id=$1`, userID).Scan(&active, &used, &issued)
	if err != nil {
		return err
	}
	switch {
	case issued >= a.PerMinute:
		return infraerrors.TooManyRequests("UPLOAD_RATE", "申请过于频繁，请稍后重试")
	case active >= a.Concurrency:
		return infraerrors.TooManyRequests("UPLOAD_CONCURRENCY", "请先完成或取消正在上传的文件")
	case used+size > a.QuotaMiB<<20:
		return infraerrors.TooManyRequests("UPLOAD_QUOTA", "临时空间不足，请删除不再使用的文件或等待清理")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO r2_api_upload_issues(user_id) VALUES($1)", userID)
	return err
}

type R2APITicket struct {
	ID        string `json:"upload_id"`
	URL       string `json:"upload_url"`
	ExpiresIn int64  `json:"expires_in"`
}

type R2TemporaryURL struct {
	URL       string `json:"url"`
	ExpiresIn int64  `json:"expires_in"`
}

func apiUploadOwner(key *APIKey) string { return fmt.Sprintf("api:%d:%d", key.UserID, key.ID) }

func (s *R2BucketService) BeginAPIUpload(ctx context.Context, key *APIKey, size int64, mime string) (*R2APITicket, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	a := settings.API
	if !a.Enabled {
		return nil, infraerrors.Forbidden("UPLOAD_DISABLED", "API 直传未开启")
	}
	if a.MinBalance > 0 && key.User.Balance < a.MinBalance {
		return nil, infraerrors.Forbidden("UPLOAD_BALANCE", "余额未达到上传要求")
	}
	if size <= 0 || size > a.MaxMiB<<20 {
		return nil, infraerrors.BadRequest("UPLOAD_SIZE", fmt.Sprintf("文件大小必须大于 0 且不超过 %d MiB", a.MaxMiB))
	}
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "video/mp4", "video/webm", "video/quicktime":
	default:
		return nil, infraerrors.BadRequest("UPLOAD_TYPE", "支持 PNG、JPEG、WebP、GIF 图片和 MP4、WebM、MOV 参考视频")
	}
	until := time.Now().Add(time.Duration(a.RetentionMinutes) * time.Minute)
	ticket, err := s.beginUpload(ctx, apiUploadOwner(key), "upload_"+uuid.NewString(), R2UploadRequest{Size: size, ContentType: mime}, &until, settings, &key.UserID)
	if err != nil {
		return nil, err
	}
	return &R2APITicket{ID: ticket.ID, URL: ticket.URLs[0], ExpiresIn: int64(time.Until(ticket.expires) / time.Second)}, nil
}

// Claim one upload without holding a database connection while talking to R2.
// A repeated completion can recover the link after a lost response, without extending its lifetime.
func (s *R2BucketService) EndAPIUpload(ctx context.Context, key *APIKey, id string, remove bool) (*R2TemporaryURL, error) {
	owner := apiUploadOwner(key)
	var j r2Job
	err := j.scan(s.db.QueryRowContext(ctx, `UPDATE r2_uploads SET retry_at=now()+interval '1 minute'
 WHERE id=$1 AND owner_id=$2 AND (retry_at IS NULL OR retry_at<=now())
 AND ((finished_at IS NULL AND multipart_id<>'' AND expires_at>now()) OR ($3 AND finished_at IS NOT NULL AND delete_at>now()))
 RETURNING `+r2JobFields, id, owner, remove))
	if errors.Is(err, sql.ErrNoRows) {
		if !remove {
			return s.temporaryURL(ctx, owner, id)
		}
		return nil, errR2Expired
	}
	if err != nil {
		return nil, err
	}
	if remove && j.upload != "" {
		err = s.abort(ctx, j)
	} else {
		var client *s3.Client
		client, _, err = s.storage(ctx, j)
		if err == nil {
			if remove {
				err = s.deleteObject(ctx, client, j)
			} else {
				err = s.completeUpload(ctx, client, j, 0)
			}
		}
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = s.db.ExecContext(cleanup, "UPDATE r2_uploads SET retry_at=NULL WHERE id=$1", id)
		return nil, err
	}
	if remove {
		return nil, nil
	}
	return s.temporaryURL(ctx, owner, id)
}

func (s *R2BucketService) deleteObject(ctx context.Context, client *s3.Client, j r2Job) error {
	if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &j.bucket, Key: &j.key}); err != nil {
		return errR2Transfer
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM r2_uploads WHERE id=$1", j.id)
	return err
}
