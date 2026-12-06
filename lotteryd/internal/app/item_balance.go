package app

import (
	"context"
	"log/slog"
	"time"
)

func (ap *App) RunItemBalances(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if ap.Cfg.DisableSettlement || ap.Cfg.InternalToken == "" {
			continue
		}
		for range 100 {
			workCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
			r, err := ap.Store.NextItemBalance(workCtx)
			if err == nil && r != nil {
				err = ap.Sub2API.ApplyItemBalance(workCtx, ap.Cfg.InternalToken, *r)
				finishCtx, finishCancel := context.WithTimeout(ctx, 5*time.Second)
				finishErr := ap.Store.FinishItemBalance(finishCtx, r.EffectID, err)
				finishCancel()
				if finishErr != nil {
					err = finishErr
				}
			}
			cancel()
			if err != nil {
				slog.Warn("item balance settlement pending", "error", err)
				break
			}
			if r == nil {
				break
			}
		}
	}
}
