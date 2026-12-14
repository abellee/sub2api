package service

import (
	"context"
	"log/slog"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

type IdleTrialScheduler struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func nextTrialSnapshot(now time.Time) time.Time {
	local := now.In(time.FixedZone("CST", 8*3600))
	next := time.Date(local.Year(), local.Month(), local.Day(), 0, 10, 0, 0, local.Location())
	if !next.After(local) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func StartIdleTrialScheduler(client *dbent.Client) *IdleTrialScheduler {
	ctx, cancel := context.WithCancel(context.Background())
	job := &IdleTrialScheduler{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(job.done)
		// 启动补齐错过的最近一批。数据库日期唯一键保证已有批次不会重算。
		for ctx.Err() == nil {
			next := nextTrialSnapshot(time.Now())
			run, stop := context.WithTimeout(ctx, 5*time.Minute)
			err := snapshotIdleTrials(run, client)
			stop()
			delay := time.Until(next)
			if err != nil && ctx.Err() == nil {
				slog.Error("ember snapshot failed", "err", err)
				delay = min(delay, time.Minute)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
	}()
	return job
}

func (j *IdleTrialScheduler) Stop() {
	if j != nil {
		j.cancel()
		<-j.done
	}
}
