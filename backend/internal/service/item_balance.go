package service

import (
	"context"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type ItemBalanceRequest struct {
	EffectID string `json:"effect_id"`
	EventID  string `json:"event_id"`
	UserID   int64  `json:"user_id"`
	ItemID   int64  `json:"item_id"`
	Amount   string `json:"amount"`
	Note     string `json:"note"`
}

func (r *ItemBalanceRequest) Validate() error {
	if r.UserID <= 0 || r.ItemID <= 0 || len(r.Note) > 1000 {
		return ErrUsageEffectInvalid
	}
	for _, v := range []string{r.EffectID, r.EventID} {
		if strings.TrimSpace(v) == "" || len(v) > 200 {
			return ErrUsageEffectInvalid
		}
	}
	if !usageEffectAmount.MatchString(r.Amount) {
		return ErrUsageEffectInvalid
	}
	n, _ := decimal.NewFromString(r.Amount)
	if !n.IsPositive() || n.GreaterThan(decimal.NewFromInt(1000000)) {
		return ErrUsageEffectInvalid
	}
	return nil
}

type ItemBalanceSettler interface {
	ApplyItemBalance(context.Context, *ItemBalanceRequest) error
}

func (s *UsageService) ApplyItemBalance(ctx context.Context, r *ItemBalanceRequest) error {
	if err := r.Validate(); err != nil {
		return err
	}
	repo, ok := s.usageRepo.(ItemBalanceSettler)
	if !ok {
		return infraerrors.ServiceUnavailable("ITEM_BALANCE_UNAVAILABLE", "item balance unavailable")
	}
	if err := repo.ApplyItemBalance(ctx, r); err != nil {
		return err
	}
	s.invalidateUsageCaches(ctx, r.UserID, true)
	if s.billingCache != nil {
		return s.billingCache.InvalidateUserBalance(ctx, r.UserID)
	}
	return nil
}
