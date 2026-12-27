package app

import (
	"context"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"time"
)

func (ap *App) evaluateConditions(ctx context.Context, a *lottery.Activity, userID int64, email string, registeredAt *time.Time, now time.Time, usages map[int64]*lottery.UserUsage) (lottery.Eligibility, error) {
	if usages == nil {
		var loadErr error
		usages, loadErr = ap.userUsageWindow(ctx, userID, email, []lottery.Activity{*a})
		if loadErr != nil {
			return lottery.Eligibility{}, loadErr
		}
		for _, c := range a.Conditions {
			if c.Dimension == lottery.DimensionRegisteredDays {
				applyRegistered(usages, userID, email, ap.registeredAt(ctx, userID, email, registeredAt))
				break
			}
		}
	}
	if err := ap.fillHistoricalRecharge(ctx, usages, userID, email, a.Conditions); err != nil {
		return lottery.Eligibility{}, err
	}
	return a.Evaluate(usages[userID], now), nil
}

// 只核对管理员自己的条件，不报名、不扣积分。
func (ap *App) PreviewEmber(ctx context.Context, a *lottery.Activity, userID int64, email string, registeredAt *time.Time) (lottery.Eligibility, error) {
	return ap.evaluateConditions(ctx, a, userID, email, registeredAt, time.Now(), nil)
}

func isEmber(a *lottery.Activity) bool {
	for _, prize := range a.Prizes {
		if prize.PrizeType == lottery.PrizeEmberBalance {
			return true
		}
	}
	return false
}

func (ap *App) EmberInvitation(ctx context.Context, id, userID int64, email, role string, registeredAt *time.Time) (*ActivityView, error) {
	a, err := ap.Store.GetActivity(id)
	if err != nil {
		return nil, err
	}
	if !isEmber(a) || a.Status == "deleted" || (a.Status != "active" && a.DrawnAt.IsZero()) {
		return nil, store.ErrNotFound
	}
	state, err := ap.Store.UserActivityRecords(userID)
	if err != nil {
		return nil, err
	}
	v, err := ap.buildActivityView(ctx, a, userID, email, registeredAt, time.Now(), nil, false, state)
	if err != nil {
		return nil, err
	}
	if !CanAccessAdmin(role) && !a.Visibility.ShowsTo(email, v.Joined || v.Won != nil || v.Eligible) {
		return nil, store.ErrNotVisible
	}
	if state.Removed[id] {
		v.EligibleReason = "已退出或被移出本场余烬回响，无法再次参与"
	} else if v.Eligible && a.MaxParticipants > 0 && state.Counts[id] >= a.MaxParticipants {
		v.Eligible = false
		v.EligibleReason = "本场参与人数已满"
	}
	return v, nil
}
