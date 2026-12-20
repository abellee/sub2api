package mediahub

import (
	"context"
	"errors"
	"strconv"
	"time"
)

// LibraryPage uses a stable cursor so clearing a large library never stops at the legacy 200-row limit.
func (s *ResultLinkStore) LibraryPage(ctx context.Context, userID int64, after, kind string) ([]ResultLink, string, error) {
	if s == nil || s.db == nil {
		return nil, "", errors.New("media result database is not configured")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,user_id,task_id,file_id,model,download_url,content_type,size_bytes,sha256,created_at FROM media_generation_files WHERE user_id=$1 AND ready=true AND deleted_at IS NULL AND ($2='' OR (created_at,id)<(SELECT created_at,id FROM media_generation_files WHERE user_id=$1 AND id=$2)) AND (content_type LIKE 'image/%' OR content_type LIKE 'video/%') AND ($3='' OR content_type LIKE $3 || '/%') ORDER BY created_at DESC,id DESC LIMIT 51`, userID, after, kind)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()
	out := []ResultLink{}
	for rows.Next() {
		var v ResultLink
		if err = rows.Scan(&v.ID, &v.UserID, &v.TaskID, &v.FileID, &v.Model, &v.DownloadURL, &v.ContentType, &v.SizeBytes, &v.SHA256, &v.CreatedAt); err != nil {
			return nil, "", err
		}
		v.applyDeletion()
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > 50 {
		out = out[:50]
		next = out[49].ID
	}
	return out, next, nil
}

func (s *ResultLinkStore) MarkUserDeleted(ctx context.Context, userID int64, record ResultLink) error {
	if s == nil || s.db == nil {
		return errors.New("media result database is not configured")
	}
	const mark = `UPDATE media_generation_files SET deleted_at=$3,delete_reason='user_deleted' WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL`
	now := time.Now()
	if record.UpstreamURL == "" {
		_, err := s.db.ExecContext(ctx, mark, userID, record.ID, now)
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, mark, userID, record.ID, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE r2_uploads SET delete_at=$3 WHERE id=$1 AND owner_id=$2 AND finished_at IS NOT NULL AND delete_at IS NULL`, "media:"+record.TaskID+":"+record.FileID, "media:"+strconv.FormatInt(userID, 10), now); err != nil {
		return err
	}
	return tx.Commit()
}
