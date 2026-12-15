package app

import (
	"context"
	"log/slog"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"time"
)

func (ap *App) ScheduledEmber(ctx context.Context, id, uid int64, email string, reg *time.Time) (*ActivityView, error) {
	runs, err := ap.Store.ActiveAirdrops(ctx, uid, true)
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		if r.ID != id || !r.Config.IsEmber() {
			continue
		}
		c := r.Config
		usage, err := ap.airdropUsage(ctx, c, uid, email, reg)
		if err != nil {
			return nil, err
		}
		a := c.Activity()
		e := a.Evaluate(usage, time.Now())
		if !a.Visibility.ShowsTo(email, e.Eligible) {
			return nil, store.ErrNotVisible
		}
		blocked, err := ap.Store.AirdropRepeatBlocked(ctx, c, uid, id)
		if err != nil {
			return nil, err
		}
		available, err := ap.Store.AirdropAvailable(ctx, c, id, uid)
		if err != nil {
			return nil, err
		}
		switch {
		case blocked:
			e.Eligible, e.Reason = false, "不符合本场重复参与规则"
		case !available:
			e.Eligible, e.Reason = false, "本场参与人数已满"
		case e.Eligible && r.SearchBlockedReason != "":
			e.Eligible, e.Reason = false, r.SearchBlockedReason
		}
		phase := "joining"
		if time.Now().Before(r.StartsAt) {
			phase = "upcoming"
		}
		return &ActivityView{EmberBudget: c.Rewards.Budget, EmberVersion: r.EmberVersion, EntryCost: &r.NextEntryCost, ExtraEntryCost: c.ExtraSearchCost, MaxSearchesPerUser: r.MaxSearchesPerUser, ExtraSearchesPerUser: r.ExtraSearchesPerUser, AllowExtraSearch: r.AllowExtraSearch, MaxWinsPerUser: r.MaxWinsPerUser, DrawCount: r.DrawCount, Wins: r.Wins, ID: id, Name: r.Name, Description: r.Description, StartsAt: r.StartsAt, DrawsAt: r.EndsAt, Phase: phase, Eligible: e.Eligible, EligibleReason: e.Reason, Conditions: e.Results, ConditionMatch: a.ConditionMatch, ParticipantCount: r.ParticipantCount}, nil
	}
	return nil, store.ErrNotJoinable
}
func (ap *App) OpenScheduledEmber(ctx context.Context, id, uid int64, email string, reg *time.Time, version, attempt string) (store.AirdropClaim, error) {
	var result store.AirdropClaim
	if ap.Cfg.DisableSettlement || ap.Cfg.InternalToken == "" {
		return result, ErrSettlementDisabled
	}
	c, err := ap.Store.AirdropConfig(ctx, id)
	if err != nil {
		return result, err
	}
	if !c.IsEmber() || !c.AllowsUser(uid) {
		return result, store.ErrNotJoinable
	}
	usage, err := ap.airdropUsage(FreshUserUsage(ctx), c, uid, email, reg)
	if err != nil {
		return result, err
	}
	result, err = ap.Store.OpenEmber(ctx, uid, id, usage, version, attempt)
	if err == nil && result.Won && !result.Paid {
		result.Paid = ap.payEmber(ctx, lottery.Winner{ID: result.WinnerID, ActivityID: id, UserID: uid, Value: float64(result.AmountCents) / 100})
	}
	return result, err
}
func (ap *App) payEmber(ctx context.Context, w lottery.Winner) bool {
	err := ap.Sub2API.ApplyEmberPayout(ctx, ap.Cfg.InternalToken, w)
	if err == nil {
		err = ap.Store.MarkEmberPaid(ctx, w.UserID, w.ActivityID, w.ID)
	}
	if err != nil {
		slog.Warn("ember payout pending", "winner_id", w.ID, "err", err)
	}
	return err == nil
}
func (ap *App) RetryEmberPayments(ctx context.Context) {
	if ap.Cfg.DisableSettlement || ap.Cfg.InternalToken == "" {
		return
	}
	wins, err := ap.Store.UnpaidEmbers(ctx)
	if err != nil {
		slog.Warn("read unpaid ember draws", "err", err)
		return
	}
	for _, w := range wins {
		if ctx.Err() != nil {
			return
		}
		ap.payEmber(ctx, w)
	}
}
