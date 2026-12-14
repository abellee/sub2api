package app

import (
	"context"
	"errors"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"time"
)

func (ap *App) airdropUsage(ctx context.Context, c lottery.AirdropConfig, uid int64, email string, registeredAt *time.Time) (*lottery.UserUsage, error) {
	a := c.Activity()
	usages, err := ap.userUsageWindow(ctx, uid, email, []lottery.Activity{a})
	if err != nil {
		return nil, err
	}
	if len(c.Conditions) > 0 {
		if activityNeedsRegistration(&a) {
			applyRegistered(usages, uid, email, ap.registeredAt(ctx, uid, email, registeredAt))
		}
		if err = ap.fillHistoricalRecharge(ctx, usages, uid, email, c.Conditions); err != nil {
			return nil, err
		}
	}
	if usages[uid] == nil {
		usages[uid] = &lottery.UserUsage{UserID: uid, Email: email}
	}
	return usages[uid], nil
}

func (ap *App) ActiveAirdrops(ctx context.Context, uid int64, email string, registeredAt *time.Time, includeUpcoming ...bool) ([]store.AirdropRun, error) {
	list, err := ap.Store.ActiveAirdrops(ctx, uid, includeUpcoming...)
	if err != nil {
		return nil, err
	}
	out := []store.AirdropRun{}
	for _, r := range list {
		blocked, e := ap.Store.AirdropRepeatBlocked(ctx, r.Config, uid, r.ID)
		if e != nil {
			return nil, e
		}
		if blocked {
			continue
		}
		available, e := ap.Store.AirdropAvailable(ctx, r.Config, r.ID, uid)
		if e != nil {
			return nil, e
		}
		if !available {
			continue
		}
		a := r.Config.Activity()
		usage, e := ap.airdropUsage(ctx, r.Config, uid, email, registeredAt)
		if e != nil {
			return nil, e
		}
		eligible := a.Evaluate(usage, time.Now()).Eligible
		if !a.Visibility.ShowsTo(email, eligible) {
			continue
		}
		if r.Config.IsEmber() {
			if r.DrawCount == 0 {
				// 未达标也能收到公开邀请，资格变化时更新同一场次。
				r.EmberEligible = eligible && r.SearchBlockedReason == ""
				out = append(out, r)
			}
			continue
		}
		if eligible {
			if r.StartsAt.After(time.Now()) {
				out = append(out, r)
				continue
			}
			deadline, entered, minimized, e := ap.Store.InviteAirdrop(ctx, uid, r.ID)
			if errors.Is(e, store.ErrNotJoinable) {
				continue
			}
			if e != nil {
				return nil, e
			}
			r.Minimized = minimized
			r.InviteDeadline = &deadline
			r.EnteredAt = entered
			out = append(out, r)
		}
	}
	return out, nil
}

func (ap *App) ClaimAirdrop(ctx context.Context, uid, runID int64, email string, registeredAt *time.Time, attempts ...string) (store.AirdropClaim, error) {
	if ap.Cfg.DisableSettlement {
		return store.AirdropClaim{}, ErrSettlementDisabled
	}
	attemptID := ""
	if len(attempts) > 0 {
		attemptID = attempts[0]
	}
	old, err := ap.Store.AirdropReceipt(ctx, uid, runID, attemptID)
	if err != nil {
		return store.AirdropClaim{}, err
	}
	var result store.AirdropClaim
	if old != nil {
		result = *old
	} else {
		c, e := ap.Store.AirdropConfig(ctx, runID)
		if e != nil {
			return result, e
		}
		if c.IsEmber() || !c.AllowsUser(uid) {
			return result, store.ErrNotJoinable
		}
		if e := ap.Store.RequireAirdropEntry(ctx, uid, runID); e != nil {
			return result, e
		}
		usage, e := ap.airdropUsage(FreshUserUsage(ctx), c, uid, email, registeredAt)
		if e != nil {
			return result, e
		}
		activity := c.Activity()
		eligibility := activity.Evaluate(usage, time.Now())
		if !eligibility.Eligible {
			return result, store.ErrNotEligible
		}
		if !activity.Visibility.ShowsTo(email, true) {
			return result, store.ErrNotVisible
		}
		var candidates []lottery.Participant
		if c.DrawMode != "probability" && c.MaxParticipants == 0 && len(c.Prizes) > 0 && c.Prizes[0].PrizeType != "" {
			candidates, e = ap.airdropCandidates(ctx, c, runID)
			if e != nil {
				return result, e
			}
		}
		result, err = ap.Store.ClaimAirdropAttempt(ctx, uid, runID, usage, candidates, attemptID)
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

func (ap *App) EnterAirdrop(ctx context.Context, uid, runID int64, email string, registeredAt *time.Time, requests ...string) (store.AirdropEntry, error) {
	if ap.Cfg.DisableSettlement {
		return store.AirdropEntry{}, ErrSettlementDisabled
	}
	list, err := ap.ActiveAirdrops(FreshUserUsage(ctx), uid, email, registeredAt)
	if err != nil {
		return store.AirdropEntry{}, err
	}
	for _, run := range list {
		if run.ID == runID && !run.Config.IsEmber() {
			usage, e := ap.airdropUsage(FreshUserUsage(ctx), run.Config, uid, email, registeredAt)
			if e != nil {
				return store.AirdropEntry{}, e
			}
			requestID := ""
			if len(requests) > 0 {
				requestID = requests[0]
			}
			return ap.Store.EnterAirdropWithUsage(ctx, uid, runID, usage, requestID)
		}
	}
	return store.AirdropEntry{}, store.ErrNotJoinable
}
