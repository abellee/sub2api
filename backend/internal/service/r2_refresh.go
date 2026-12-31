package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const r2IntervalKey = "r2_refresh_minutes"
const r2CleanupIntervalKey = "r2_cleanup_minutes"
const r2APIKey = "r2_api_upload"
const r2RetentionKey = "r2_retention_minutes"

type R2Settings struct {
	API              R2APISettings `json:"api_upload"`
	Minutes          int           `json:"minutes"`
	CleanupMinutes   int           `json:"cleanup_minutes"`
	RetentionMinutes int           `json:"retention_minutes"`
}

func (s *R2BucketService) Settings(ctx context.Context) (R2Settings, error) {
	values, err := s.repo.GetMultiple(ctx, []string{r2IntervalKey, r2CleanupIntervalKey, r2RetentionKey, r2APIKey})
	if err != nil {
		return R2Settings{}, err
	}
	settings := R2Settings{Minutes: 5, CleanupMinutes: 1, API: defaultR2APISettings()}
	if raw, ok := values[r2APIKey]; ok {
		if err := json.Unmarshal([]byte(raw), &settings.API); err != nil {
			return R2Settings{}, err
		}
	}
	for key, target := range map[string]*int{r2IntervalKey: &settings.Minutes, r2CleanupIntervalKey: &settings.CleanupMinutes, r2RetentionKey: &settings.RetentionMinutes} {
		if raw, ok := values[key]; ok {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return R2Settings{}, err
			}
			*target = n
		}
	}
	return settings, nil
}

func (s *R2BucketService) SetSettings(ctx context.Context, minutes int, cleanup, retention *int, api *R2APISettings) error {
	if minutes < 1 || minutes > 1440 {
		return infraerrors.BadRequest("R2_INTERVAL", "刷新间隔为 1 到 1440 分钟")
	}
	values := map[string]string{r2IntervalKey: strconv.Itoa(minutes)}
	if cleanup != nil {
		if *cleanup < 1 || *cleanup > 1440 {
			return infraerrors.BadRequest("R2_CLEANUP_INTERVAL", "清理间隔为 1 到 1440 分钟")
		}
		values[r2CleanupIntervalKey] = strconv.Itoa(*cleanup)
	}
	if retention != nil {
		if *retention < 0 || *retention > 525600 {
			return infraerrors.BadRequest("R2_RETENTION", "文件保留时长为 0 到 525600 分钟")
		}
		values[r2RetentionKey] = strconv.Itoa(*retention)
	}
	if api != nil {
		if err := api.validate(); err != nil {
			return err
		}
		raw, err := json.Marshal(api)
		if err != nil {
			return err
		}
		values[r2APIKey] = string(raw)
	}
	if err := s.repo.SetMultiple(ctx, values); err != nil {
		return err
	}
	for _, wake := range []chan struct{}{s.wake, s.cleanWake} {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *R2BucketService) Start(catalog *AppCatalogService) {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(3)
	catalog.r2 = s
	go func() {
		defer s.wg.Done()
		catalog.runUpdates(ctx)
	}()
	go s.runTimer(ctx, s.wake, r2IntervalKey, 5, s.refreshAccounts)
	go s.runTimer(ctx, s.cleanWake, r2CleanupIntervalKey, 1, s.cleanUploads)
}

func (s *R2BucketService) runTimer(ctx context.Context, wake <-chan struct{}, key string, minutes int, task func(context.Context)) {
	defer s.wg.Done()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake: // Reschedule without running an extra cleanup on every save.
		case <-timer.C:
			task(ctx)
		}
		raw, _ := s.repo.GetValue(ctx, key)
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			minutes = n
		}
		timer.Reset(time.Duration(minutes) * time.Minute)
	}
}

func (s *R2BucketService) refreshAccounts(ctx context.Context) {
	s.refreshVideoLinks(ctx)
	accounts, err := s.Accounts(ctx)
	if err != nil {
		slog.Warn("R2 account refresh failed")
	}
	for _, a := range accounts {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.Buckets(ctx, a.AccountID); err != nil {
			slog.Warn("R2 snapshot refresh failed", "account_id", a.AccountID)
		}
	}
}

func (s *R2BucketService) Stop() {
	if s.cancel != nil {
		s.cancel()
		s.wg.Wait()
	}
}

func (s *R2BucketService) storeSnapshot(ctx context.Context, id string, snap R2Snapshot) error {
	buckets := snap.Buckets
	// New buckets sometimes have no analytics yet. Only a successful empty listing proves zero usage.
	for i := range buckets {
		b := &buckets[i]
		if b.Usage != nil || snap.AccountUsage != nil {
			continue
		}
		client, _, err := s.storage(ctx, r2Job{account: id, region: b.Jurisdiction})
		if err != nil {
			continue
		}
		measured := time.Now().UTC().Format(time.RFC3339Nano)
		list, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &b.Name, MaxKeys: aws.Int32(1)})
		if err == nil && len(list.Contents) == 0 && !aws.ToBool(list.IsTruncated) {
			b.Usage = &R2Usage{MeasuredAt: measured}
		}
	}
	data, err := json.Marshal(buckets)
	if err != nil {
		return err
	}
	var total any
	if snap.AccountUsage != nil {
		encoded, err := json.Marshal(snap.AccountUsage)
		if err != nil {
			return err
		}
		total = string(encoded)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO r2_snapshots(account_id,buckets,account_usage) VALUES($1,$2,$3)
 ON CONFLICT(account_id) DO UPDATE SET buckets=excluded.buckets,account_usage=excluded.account_usage,checked_at=now()`, id, string(data), total)
	return err
}

type R2Snapshot struct {
	AccountUsage *R2Usage   `json:"account_usage,omitempty"`
	Buckets      []R2Bucket `json:"buckets"`
	CheckedAt    time.Time  `json:"checked_at"`
}
type r2Reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Keep unreported uploads in the quota until the bucket's next measurement.
func r2Snapshot(ctx context.Context, db r2Reader, id string) (R2Snapshot, error) {
	var snap R2Snapshot
	var raw, total []byte
	if err := db.QueryRowContext(ctx, "SELECT buckets,checked_at,account_usage FROM r2_snapshots WHERE account_id=$1", id).Scan(&raw, &snap.CheckedAt, &total); err != nil {
		return snap, err
	}
	if err := json.Unmarshal(raw, &snap.Buckets); err != nil {
		return snap, err
	}
	if len(total) > 0 {
		if err := json.Unmarshal(total, &snap.AccountUsage); err != nil {
			return snap, err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT jurisdiction,bucket,bytes,finished_at FROM r2_uploads WHERE account_id=$1 AND (finished_at IS NULL OR finished_at>now()-interval '24 hours')`, id)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	for rows.Next() {
		var j, name string
		var size int64
		var finished sql.NullTime
		if err := rows.Scan(&j, &name, &size, &finished); err != nil {
			return snap, err
		}
		for i := range snap.Buckets {
			b := &snap.Buckets[i]
			if b.Jurisdiction != j || b.Name != name {
				continue
			}
			if !finished.Valid {
				b.Reserved += size
			} else {
				usage := b.Usage
				if snap.AccountUsage != nil {
					usage = snap.AccountUsage
				}
				if usage == nil {
					break
				}
				measured, _ := time.Parse(time.RFC3339, usage.MeasuredAt)
				if finished.Time.After(measured) {
					usage.Payload += uint64(size)
					usage.Objects++
				}
			}
			break
		}
	}
	return snap, rows.Err()
}
func (s *R2BucketService) Snapshot(ctx context.Context, id string, refresh bool) (R2Snapshot, error) {
	if !refresh {
		snap, err := r2Snapshot(ctx, s.db, id)
		if !errors.Is(err, sql.ErrNoRows) {
			return snap, err
		}
	}
	if _, err := s.Buckets(ctx, id); err != nil {
		return R2Snapshot{}, err
	}
	return r2Snapshot(ctx, s.db, id)
}
