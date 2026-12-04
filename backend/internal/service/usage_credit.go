package service

import (
	"context"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type UsageCreditRequest struct {
	EffectID        string `json:"effect_id"`
	EventID         string `json:"event_id"`
	UserID          int64  `json:"user_id"`
	APIKeyID        int64  `json:"api_key_id"`
	RequestID       string `json:"request_id"`
	ItemID          int64  `json:"item_id"`
	Amount          string `json:"amount"`
	RemainingCredit string `json:"remaining_credit"`
}

func (r *UsageCreditRequest) Validate() error {
	if r.UserID <= 0 || r.APIKeyID <= 0 || r.ItemID <= 0 {
		return ErrUsageEffectInvalid
	}
	for _, v := range []string{r.EffectID, r.EventID, r.RequestID} {
		if strings.TrimSpace(v) == "" || len(v) > 200 {
			return ErrUsageEffectInvalid
		}
	}
	if !usageEffectAmount.MatchString(r.Amount) || !usageEffectAmount.MatchString(r.RemainingCredit) {
		return ErrUsageEffectInvalid
	}
	n, _ := decimal.NewFromString(r.Amount)
	remaining, _ := decimal.NewFromString(r.RemainingCredit)
	if !n.IsPositive() || n.GreaterThan(decimal.NewFromInt(1000000)) || remaining.GreaterThan(decimal.NewFromInt(1000000)) {
		return ErrUsageEffectInvalid
	}
	return nil
}

type UsageCreditResult struct {
	GroupID          int64
	SubscriptionBill bool
}
type UsageCreditSettler interface {
	ApplyUsageCredit(context.Context, *UsageCreditRequest) (*UsageCreditResult, error)
}

func (s *UsageService) ApplyUsageCredit(ctx context.Context, r *UsageCreditRequest) error {
	if err := r.Validate(); err != nil {
		return err
	}
	repo, ok := s.usageRepo.(UsageCreditSettler)
	if !ok {
		return infraerrors.ServiceUnavailable("USAGE_CREDIT_UNAVAILABLE", "usage credit unavailable")
	}
	result, err := repo.ApplyUsageCredit(ctx, r)
	if err != nil {
		return err
	}
	// Invalidation is repeated on idempotent retries, including after a cache outage.
	s.invalidateUsageCaches(ctx, r.UserID, true)
	if s.billingCache != nil {
		if err = s.billingCache.InvalidateUserBalance(ctx, r.UserID); err != nil {
			return err
		}
		if result.SubscriptionBill && result.GroupID > 0 {
			if s.subscriptions != nil {
				if err = s.subscriptions.invalidateSubscriptionCaches(r.UserID, result.GroupID); err != nil {
					return err
				}
			} else {
				if err = s.billingCache.InvalidateSubscription(ctx, r.UserID, result.GroupID); err != nil {
					return err
				}
				if err = s.billingCache.PublishSubscriptionCacheInvalidation(ctx, subCacheKey(r.UserID, result.GroupID)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
