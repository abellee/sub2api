package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
)

// A stable upload ID lets a retried callback recover the same object if the response
// to CompleteMultipartUpload was lost. Object keys themselves are unguessable.
func (s *R2BucketService) VideoArchive(ctx context.Context, action string, user int64, task, file string, size int64, ct string) (*R2Ticket, error) {
	owner := "media:" + strconv.FormatInt(user, 10)
	id := "media:" + task + ":" + file
	switch action {
	case "begin":
		ext := ".mp4"
		switch ct {
		case "video/webm":
			ext = ".webm"
		case "video/quicktime":
			ext = ".mov"
		case "video/mp4":
		default:
			if !strings.HasPrefix(ct, "video/") {
				return nil, errR2Config
			}
			ext = ""
		}
		return s.BeginUpload(ctx, owner, id, R2UploadRequest{Size: size, Name: "video" + ext, ContentType: ct}, nil)
	case "cancel":
		_, err := s.EndUpload(ctx, owner, id, true)
		return &R2Ticket{}, err
	case "complete":
		link, err := s.EndUpload(ctx, owner, id, false)
		if err != nil {
			return nil, err
		}
		return &R2Ticket{DownloadURL: link}, nil
	case "lookup":
		var j r2Job
		err := j.scan(s.db.QueryRowContext(ctx, "SELECT "+r2JobFields+" FROM r2_uploads WHERE id=$1 AND owner_id=$2 AND finished_at IS NOT NULL AND delete_at IS NULL", id, owner))
		if errors.Is(err, sql.ErrNoRows) {
			return &R2Ticket{}, nil
		}
		if err != nil {
			return nil, err
		}
		client, endpoint, err := s.storage(ctx, j)
		if err != nil {
			return nil, err
		}
		link, err := r2DownloadLink(ctx, client, endpoint, j, 0)
		if err != nil {
			return nil, err
		}
		return &R2Ticket{DownloadURL: link}, nil
	default:
		return nil, errR2Config
	}
}

// A private bucket has no permanent public URL. Renew delivered links ahead of
// expiry, including consumers which read download_url directly (MCP history).
func (s *R2BucketService) refreshVideoLinks(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.user_id,f.task_id,f.file_id FROM r2_uploads r
 JOIN media_generation_files f ON r.id='media:'||f.task_id||':'||f.file_id
 WHERE r.owner_id LIKE 'media:%' AND r.finished_at IS NOT NULL AND r.delete_at IS NULL
 AND f.deleted_at IS NULL AND f.ready AND f.upstream_url<>'' AND f.download_url LIKE '%X-Amz-Signature=%'
 AND r.expires_at<now() ORDER BY r.expires_at LIMIT 100`)
	if err != nil {
		slog.Warn("R2 video link refresh unavailable")
		return
	}
	type ref struct {
		user       int64
		task, file string
	}
	var refs []ref
	for rows.Next() {
		var v ref
		if err = rows.Scan(&v.user, &v.task, &v.file); err != nil {
			break
		}
		refs = append(refs, v)
	}
	rows.Close()
	if err != nil || rows.Err() != nil {
		slog.Warn("R2 video link refresh incomplete")
	}
	for _, v := range refs {
		ticket, err := s.VideoArchive(ctx, "lookup", v.user, v.task, v.file, 0, "")
		if err != nil || ticket.DownloadURL == "" {
			continue
		}
		_, err = s.db.ExecContext(ctx, `WITH refreshed AS (UPDATE media_generation_files SET download_url=$4 WHERE user_id=$1 AND task_id=$2 AND file_id=$3 AND deleted_at IS NULL RETURNING task_id,file_id)
 UPDATE r2_uploads SET expires_at=now()+interval '5 days' FROM refreshed WHERE id='media:'||refreshed.task_id||':'||refreshed.file_id`, v.user, v.task, v.file, ticket.DownloadURL)
		if err != nil {
			slog.Warn("R2 video link refresh failed")
		}
	}
}
