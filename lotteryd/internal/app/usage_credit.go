package app

import (
	"context"
	"log/slog"
	"lotteryd/internal/effects"
	"time"
)

type creditSystem struct{ app *App }

func (c creditSystem) ApplyUsageCredit(ctx context.Context, r effects.CreditRequest) error {
	return c.app.Sub2API.ApplyUsageCredit(ctx, c.app.Cfg.InternalToken, r)
}
func (ap *App) RunUsageCredits(ctx context.Context) {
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
			r, err := ap.Store.NextUsageCredit(workCtx)
			if err == nil && r != nil {
				err = effects.Execute(workCtx, creditSystem{ap}, *r)
				finishCtx, finishCancel := context.WithTimeout(ctx, 5*time.Second)
				finishErr := ap.Store.FinishUsageCredit(finishCtx, r.EffectID, err)
				finishCancel()
				if finishErr != nil {
					err = finishErr
				}
			}
			cancel()
			if err != nil {
				slog.Warn("usage credit settlement pending", "error", err)
				break
			}
			if r == nil {
				break
			}
		}
	}
}
