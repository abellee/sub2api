package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/appcatalog"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type catalogFile struct {
	UploadID, Revision, Label, Version string
	Size                               int64
}

type CatalogDownload struct {
	Slot    string `json:"slot"`
	Label   string `json:"label"`
	Version string `json:"version"`
	Size    int64  `json:"size"`
}
type CatalogEntry struct {
	appcatalog.App
	Downloads     []CatalogDownload `json:"downloads,omitempty"`
	DownloadCount *int64            `json:"download_count,omitempty"`
	UpdateSource  string            `json:"update_source,omitempty"`
	Checking      bool              `json:"checking,omitempty"`
	CheckedAt     *time.Time        `json:"checked_at,omitempty"`
	UpdateError   string            `json:"update_error,omitempty"`
	LatestVersion string            `json:"latest_version,omitempty"`
}

func catalogKey(app appcatalog.App, src catalogSource) string {
	return fmt.Sprintf("%d:%x", app.ID, sha256.Sum256([]byte(app.CreatedAt.UTC().Format(time.RFC3339Nano)+"|"+src.Kind+"|"+src.Address)))
}

func (s *AppCatalogService) Entries(ctx context.Context, admin bool) ([]CatalogEntry, error) {
	apps, err := s.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]CatalogEntry, len(apps))
	var keys []string
	byKey := map[string]*CatalogEntry{}
	for i, app := range apps {
		entry := &entries[i]
		entry.App = app
		if !admin {
			entry.FetchError = ""
		}
		src := detectCatalogSource(app)
		if src.Kind == "" {
			continue
		}
		if admin {
			entry.UpdateSource = src.Kind
		}
		key := catalogKey(app, src)
		keys = append(keys, key)
		byKey[key] = entry
	}
	if admin && len(entries) > 0 && s.r2 != nil {
		if err := s.loadCatalogDownloadCounts(ctx, entries); err != nil {
			return nil, err
		}
	}
	if len(keys) == 0 || s.r2 == nil {
		return entries, nil
	}
	rows, err := s.r2.db.QueryContext(ctx, `SELECT source_key,checked_at,COALESCE(lease_until>now(),false) OR next_check<=now(),error_message,latest_version,files
 FROM app_catalog_updates WHERE source_key=ANY($1)`, pq.Array(keys))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, message, latest string
		var raw []byte
		var checked *time.Time
		var checking bool
		if err = rows.Scan(&key, &checked, &checking, &message, &latest, &raw); err != nil {
			return nil, err
		}
		entry := byKey[key]
		if admin {
			entry.UpdateError = message
			entry.CheckedAt = checked
			entry.Checking = checking
			entry.LatestVersion = latest
		}
		files := map[string]catalogFile{}
		if err = json.Unmarshal(raw, &files); err != nil {
			return nil, err
		}
		for slot, f := range files {
			entry.Downloads = append(entry.Downloads, CatalogDownload{slot, f.Label, f.Version, f.Size})
		}
		sort.Slice(entry.Downloads, func(i, j int) bool { return entry.Downloads[i].Label < entry.Downloads[j].Label })
		if len(entry.Downloads) > 0 {
			entry.Version = entry.Downloads[0].Version
			for _, f := range entry.Downloads {
				if f.Version != entry.Version {
					entry.Version = ""
					break
				}
			}
		}
	}
	return entries, rows.Err()
}

func (s *AppCatalogService) loadCatalogDownloadCounts(ctx context.Context, entries []CatalogEntry) error {
	ids := make([]int64, len(entries))
	for i := range entries {
		ids[i] = entries[i].ID
	}
	rows, err := s.r2.db.QueryContext(ctx, `SELECT app_id, download_count
 FROM app_catalog_download_counts WHERE app_id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	counts := make(map[int64]int64, len(entries))
	for rows.Next() {
		var id, count int64
		if err := rows.Scan(&id, &count); err != nil {
			return err
		}
		counts[id] = count
	}
	for i := range entries {
		count := counts[entries[i].ID]
		entries[i].DownloadCount = &count
	}
	return rows.Err()
}

func (s *AppCatalogService) appSource(ctx context.Context, id int64) (string, error) {
	var app appcatalog.App
	if err := s.getJSON(ctx, fmt.Sprintf("/v1/apps/%d", id), &app); err != nil {
		return "", err
	}
	src := detectCatalogSource(app)
	if src.Kind == "" {
		return "", infraerrors.BadRequest("APP_SOURCE", "未识别到更新源")
	}
	return catalogKey(app, src), nil
}

func (s *AppCatalogService) WakeUpdates() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *AppCatalogService) QueueCheck(ctx context.Context, id int64) error {
	key, err := s.appSource(ctx, id)
	if err != nil {
		return err
	}
	_, err = s.r2.db.ExecContext(ctx, `INSERT INTO app_catalog_updates(source_key) VALUES($1)
 ON CONFLICT(source_key) DO UPDATE SET next_check=now()`, key)
	if err == nil {
		s.WakeUpdates()
	}
	return err
}

func (s *AppCatalogService) runUpdates(ctx context.Context) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-timer.C:
		}
		apps, err := s.ListApps(ctx)
		if err == nil {
			for _, app := range apps {
				if ctx.Err() != nil {
					return
				}
				src := detectCatalogSource(app)
				if src.Kind == "" {
					continue
				}
				if err = s.checkCatalogApp(ctx, catalogKey(app, src), src); err != nil && ctx.Err() == nil {
					slog.Warn("App catalog check failed", "app_id", app.ID, "error", err)
				}
			}
		}
		timer.Reset(time.Minute)
	}
}

func (s *AppCatalogService) checkCatalogApp(ctx context.Context, key string, src catalogSource) error {
	lease := uuid.NewString()
	var raw []byte
	err := s.r2.db.QueryRowContext(ctx, `INSERT INTO app_catalog_updates AS u(source_key,lease_until,lease_id)
 VALUES($1,now()+interval '40 minutes',$2)
 ON CONFLICT(source_key) DO UPDATE SET lease_until=excluded.lease_until,lease_id=excluded.lease_id
 WHERE u.next_check<=now() AND (u.lease_until IS NULL OR u.lease_until<=now()) RETURNING files`, key, lease).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	files := map[string]catalogFile{}
	if err = json.Unmarshal(raw, &files); err != nil {
		return err
	}
	assets, discoverErr := s.discoverAssets(ctx, src)
	var issues, versions []string
	if discoverErr != nil {
		issues = append(issues, discoverErr.Error())
	}
	for _, a := range assets {
		if ctx.Err() != nil {
			break
		}
		if a.Version == "" {
			issues = append(issues, "版本号为空")
			continue
		}
		if len(versions) == 0 || versions[len(versions)-1] != a.Version {
			versions = append(versions, a.Version)
		}
		old := files[a.Slot]
		if !a.newerThan(old) {
			continue
		}
		f, err := s.mirrorAsset(ctx, key, lease, a, old)
		if err != nil {
			issues = append(issues, a.Label+" · "+err.Error())
			if errors.Is(err, errR2Space) || errors.Is(err, errR2Config) || errors.Is(err, errCatalogLease) {
				break
			}
			continue
		}
		files[a.Slot] = f
	}
	wait := 60
	if len(issues) > 0 {
		wait = 10
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		wait = 0
	}
	_, err = s.r2.db.ExecContext(finish, `UPDATE app_catalog_updates SET checked_at=now(),lease_until=NULL,lease_id='',
 error_message=left($3,800),latest_version=left($4,200),next_check=now()+$5::integer*interval '1 minute'
 WHERE source_key=$1 AND lease_id=$2`, key, lease, strings.Join(issues, " / "), strings.Join(versions, " · "), wait)
	return err
}

func (s *AppCatalogService) Download(ctx context.Context, id int64, slot string) (string, error) {
	key, err := s.appSource(ctx, id)
	if err != nil {
		return "", err
	}
	var j r2Job
	err = j.scan(s.r2.db.QueryRowContext(ctx, `SELECT `+r2JobFields+` FROM r2_uploads
 WHERE id=(SELECT files->$2::text->>'UploadID' FROM app_catalog_updates WHERE source_key=$1)
 AND owner_id='app:'||$1 AND finished_at IS NOT NULL AND delete_at IS NULL`, key, slot))
	if errors.Is(err, sql.ErrNoRows) {
		return "", infraerrors.NotFound("APP_FILE", "安装包尚未就绪")
	}
	if err != nil {
		return "", err
	}
	client, endpoint, err := s.r2.storage(ctx, j)
	if err != nil {
		return "", err
	}
	link, err := r2DownloadLink(ctx, client, endpoint, j, 0)
	if err != nil {
		return "", err
	}
	// A busy counter must not prevent an installer download.
	countCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := s.r2.db.ExecContext(countCtx, `INSERT INTO app_catalog_download_counts AS c (app_id, download_count)
 VALUES ($1, 1) ON CONFLICT (app_id) DO UPDATE SET download_count = c.download_count + 1`, id); err != nil {
		slog.Warn("App catalog download count failed", "app_id", id, "error", err)
	}
	return link, nil
}
