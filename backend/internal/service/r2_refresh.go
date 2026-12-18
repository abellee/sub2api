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
const R2Capacity int64 = 10_000_000_000

func (s *R2BucketService) Interval(ctx context.Context) int {
	raw, _ := s.repo.GetValue(ctx, r2IntervalKey)
	minutes, err := strconv.Atoi(raw)
	if err != nil || minutes < 1 {
		return 5
	}
	return minutes
}
func (s *R2BucketService) SetInterval(ctx context.Context, minutes int) error {
	if minutes < 1 || minutes > 1440 {
		return infraerrors.BadRequest("R2_INTERVAL", "刷新间隔为 1 到 1440 分钟")
	}
	if err := s.repo.Set(ctx, r2IntervalKey, strconv.Itoa(minutes)); err != nil {
		return err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}
func (s *R2BucketService) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		cleanup := time.NewTicker(time.Minute)
		defer cleanup.Stop()
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-cleanup.C:
				s.cleanUploads(ctx)
				continue
			case <-s.wake:
			case <-timer.C:
			}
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
			timer.Reset(time.Duration(s.Interval(ctx)) * time.Minute)
		}
	}()
}
func (s *R2BucketService) Stop() {
	if s.cancel != nil {
		s.cancel()
		s.wg.Wait()
	}
}

func (s *R2BucketService) storeSnapshot(ctx context.Context, id string, buckets []R2Bucket) error {
	// New buckets sometimes have no analytics yet. Only a successful empty listing proves zero usage.
	for i := range buckets {
		b := &buckets[i]
		if b.Usage != nil {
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
	_, err = s.db.ExecContext(ctx, `INSERT INTO r2_snapshots(account_id,buckets) VALUES($1,$2) ON CONFLICT(account_id) DO UPDATE SET buckets=excluded.buckets,checked_at=now()`, id, string(data))
	return err
}

type R2Snapshot struct {
	Buckets   []R2Bucket `json:"buckets"`
	CheckedAt time.Time  `json:"checked_at"`
}
type r2Reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Keep unreported uploads in the quota until the bucket's next measurement.
func r2Snapshot(ctx context.Context, db r2Reader, id string) (R2Snapshot, error) {
	var snap R2Snapshot
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT buckets,checked_at FROM r2_snapshots WHERE account_id=$1", id).Scan(&raw, &snap.CheckedAt); err != nil {
		return snap, err
	}
	if err := json.Unmarshal(raw, &snap.Buckets); err != nil {
		return snap, err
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
			} else if b.Usage != nil {
				measured, _ := time.Parse(time.RFC3339, b.Usage.MeasuredAt)
				if finished.Time.After(measured) {
					b.Usage.Payload += uint64(size)
					b.Usage.Objects++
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
