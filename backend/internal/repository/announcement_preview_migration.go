package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/pkg/announcementpreview"
)

const announcementPreviewMigration = "294_announcement_previews.sql"

// Use the same Markdown parser as new announcements. Keep only the small
// previews in memory and finish reading before writing on the same connection.
func backfillAnnouncementPreviews(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT id, content FROM announcements")
	if err != nil {
		return err
	}
	defer rows.Close()
	type preview struct {
		id             int64
		cover, summary string
	}
	var updates []preview
	for rows.Next() {
		var p preview
		var content string
		if err := rows.Scan(&p.id, &content); err != nil {
			return err
		}
		p.cover, p.summary = announcementpreview.Extract(content)
		if p.cover != "" || p.summary != "" {
			updates = append(updates, p)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range updates {
		if _, err := tx.ExecContext(ctx, "UPDATE announcements SET cover_url = $1, summary = $2 WHERE id = $3", p.cover, p.summary, p.id); err != nil {
			return err
		}
	}
	return nil
}
