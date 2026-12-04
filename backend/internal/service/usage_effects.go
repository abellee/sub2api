package service

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UsageEffect stores an executed result. Reading records never runs an effect.
type UsageEffect struct {
	EffectID        string  `json:"effect_id"`
	EventID         string  `json:"event_id"`
	Kind            string  `json:"kind"` // points, item, cost
	ItemID          int64   `json:"item_id,omitempty"`
	Value           string  `json:"value"` // awarded quantity or the effect's display value, e.g. 8折
	CostBefore      *string `json:"cost_before,omitempty"`
	CostAfter       *string `json:"cost_after,omitempty"`
	RemainingCredit *string `json:"remaining_credit,omitempty"`
}

type UsageEffectWrite struct {
	UserID    int64  `json:"user_id"`
	APIKeyID  int64  `json:"api_key_id"`
	RequestID string `json:"request_id"`
	UsageEffect
}

var (
	ErrUsageEffectInvalid  = infraerrors.BadRequest("USAGE_EFFECT_INVALID", "invalid usage effect receipt")
	ErrUsageEffectConflict = infraerrors.Conflict("USAGE_EFFECT_CONFLICT", "usage effect receipt conflicts with the recorded result")
	usageEffectAmount      = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,8})?$`)
	usageEffectQuantity    = regexp.MustCompile(`^([1-9][0-9]{0,11}|1000000000000)$`)
)

func (w *UsageEffectWrite) Validate() error {
	if w.RemainingCredit != nil {
		return ErrUsageEffectInvalid
	}
	if w.UserID <= 0 || w.APIKeyID <= 0 || strings.TrimSpace(w.RequestID) == "" || len(w.RequestID) > 200 ||
		strings.TrimSpace(w.EffectID) == "" || len(w.EffectID) > 200 || strings.TrimSpace(w.EventID) == "" || len(w.EventID) > 200 ||
		strings.TrimSpace(w.Value) == "" || !utf8.ValidString(w.Value) || utf8.RuneCountInString(w.Value) > 100 || w.ItemID < 0 {
		return ErrUsageEffectInvalid
	}
	switch w.Kind {
	case "points", "item":
		if !usageEffectQuantity.MatchString(w.Value) || w.CostBefore != nil || w.CostAfter != nil || (w.Kind == "item" && w.ItemID == 0) {
			return ErrUsageEffectInvalid
		}
	case "cost":
		if w.ItemID == 0 || w.CostBefore == nil || w.CostAfter == nil || !usageEffectAmount.MatchString(*w.CostBefore) || !usageEffectAmount.MatchString(*w.CostAfter) {
			return ErrUsageEffectInvalid
		}
	default:
		return ErrUsageEffectInvalid
	}
	return nil
}

type UsageEffectRecorder interface {
	RecordEffect(context.Context, *UsageEffectWrite) error
}

func (s *UsageService) RecordEffect(ctx context.Context, receipt *UsageEffectWrite) error {
	if err := receipt.Validate(); err != nil {
		return err
	}
	recorder, ok := s.usageRepo.(UsageEffectRecorder)
	if !ok {
		return infraerrors.ServiceUnavailable("USAGE_EFFECT_UNAVAILABLE", "usage effect recording unavailable")
	}
	return recorder.RecordEffect(ctx, receipt)
}
