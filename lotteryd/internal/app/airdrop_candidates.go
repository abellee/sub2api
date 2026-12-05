package app

import (
	"context"
	"fmt"
	"lotteryd/internal/cache"
	"lotteryd/internal/lottery"
	"time"
)

// Use the same eligible user weights and draw plan as scheduled lotteries.
// Only the opening user's outcome is settled; all other candidates keep their chance.
func (ap *App) airdropCandidates(ctx context.Context, c lottery.AirdropConfig, runID int64) ([]lottery.Participant, error) {
	return cache.Load(ap.Store.Cache(), ctx, fmt.Sprintf("airdrop:candidates:%d", runID), 30*time.Second, func() ([]lottery.Participant, error) {
		if ap.Sub2API == nil {
			return nil, ErrUsageUnavailable
		}
		users, err := ap.Sub2API.ListActiveUsers(ctx)
		if err != nil {
			return nil, err
		}
		a := c.Activity()
		usages, err := ap.usageWindow(ctx, maxWindowDays([]lottery.Activity{a}))
		if err != nil {
			return nil, err
		}
		if usages == nil {
			usages = map[int64]*lottery.UserUsage{}
		}
		out := []lottery.Participant{}
		for _, user := range users {
			if !c.AllowsUser(user.ID) || a.IsBlacklisted(user.Email) || !a.Visibility.ShowsTo(user.Email, true) {
				continue
			}
			usage := usages[user.ID]
			if usage == nil {
				usage = &lottery.UserUsage{UserID: user.ID, Email: user.Email}
				usages[user.ID] = usage
			}
			if registered, err := time.Parse(time.RFC3339, user.CreatedAt); err == nil {
				usage.RegisteredAt = &registered
			}
			if err = ap.fillHistoricalRecharge(ctx, usages, user.ID, user.Email, c.Conditions); err != nil {
				return nil, err
			}
			eligible := a.Evaluate(usage, time.Now())
			if !eligible.Eligible {
				continue
			}
			blocked, err := ap.Store.AirdropRepeatBlocked(ctx, c, user.ID, runID)
			if err != nil {
				return nil, err
			}
			if !blocked {
				out = append(out, lottery.Participant{UserID: user.ID, Email: user.Email, Weight: eligible.Weight})
			}
		}
		return out, nil
	})
}
