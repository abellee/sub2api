package effects

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ItemUsageScope struct {
	LongContextOnly   bool                 `json:"long_context_only,omitempty"`
	Models            []string             `json:"models,omitempty"`
	RequestTypes      []string             `json:"request_types,omitempty"`
	BillingModes      []string             `json:"billing_modes,omitempty"`
	GroupIDs          []int64              `json:"group_ids,omitempty"`
	TimeWindow        *ItemTimeWindow      `json:"time_window,omitempty"`
	CacheRateBelow    *float64             `json:"cache_rate_below,omitempty"`
	FirstTokenAboveMS *int64               `json:"first_token_above_ms,omitempty"`
	DeductionLimit    *ItemDeductionLimit  `json:"deduction_limit,omitempty"`
	DeductionLimits   []ItemDeductionLimit `json:"deduction_limits,omitempty"`
}

func (s ItemUsageScope) Validate() error {
	if len(s.EffectiveDeductionLimits()) > 20 {
		return errors.New("抵扣时间窗口最多 20 条")
	}
	for _, limit := range s.EffectiveDeductionLimits() {
		if err := limit.Validate(); err != nil {
			return err
		}
	}
	if s.TimeWindow != nil {
		if err := s.TimeWindow.Validate(); err != nil {
			return err
		}
	}
	invalid := errors.New("道具使用范围无效")
	if s.CacheRateBelow != nil && (math.IsNaN(*s.CacheRateBelow) || math.IsInf(*s.CacheRateBelow, 0) || *s.CacheRateBelow < 0 || *s.CacheRateBelow > 100) {
		return invalid
	}
	if s.FirstTokenAboveMS != nil && (*s.FirstTokenAboveMS < 0 || *s.FirstTokenAboveMS > math.MaxInt32) {
		return invalid
	}
	if len(s.Models) > 200 || len(s.RequestTypes) > 5 || len(s.BillingModes) > 5 || len(s.GroupIDs) > 1000 {
		return invalid
	}
	for _, list := range [][]string{s.Models, s.RequestTypes, s.BillingModes} {
		seen := map[string]bool{}
		for _, v := range list {
			if strings.TrimSpace(v) != v || v == "" || len(v) > 200 || seen[v] {
				return invalid
			}
			seen[v] = true
		}
	}
	for _, v := range s.RequestTypes {
		if !slices.Contains([]string{"ws_v2", "live", "stream", "sync", "cyber"}, v) {
			return invalid
		}
	}
	for _, v := range s.BillingModes {
		if !slices.Contains([]string{"token", "per_request", "image", "video", "content_safety"}, v) {
			return invalid
		}
	}
	seen := map[int64]bool{}
	for _, id := range s.GroupIDs {
		if id <= 0 || id > 9007199254740991 || seen[id] {
			return invalid
		}
		seen[id] = true
	}
	return nil
}

func (s ItemUsageScope) EffectiveDeductionLimits() []ItemDeductionLimit {
	if s.DeductionLimits != nil {
		return s.DeductionLimits
	}
	if s.DeductionLimit != nil {
		return []ItemDeductionLimit{*s.DeductionLimit}
	}
	return nil
}

// Missing facts cannot satisfy a restriction. Empty dimensions mean unrestricted.
func (s ItemUsageScope) Matches(data map[string]string) bool {
	return s.MatchesAt(data, time.Now())
}

func (s ItemUsageScope) MatchesAt(data map[string]string, at time.Time) bool {
	if s.LongContextOnly && data["long_context_billing_applied"] != "true" {
		return false
	}
	if s.TimeWindow != nil && !s.TimeWindow.Matches(at) {
		return false
	}
	if s.CacheRateBelow != nil {
		counts := make([]float64, 3)
		for i, key := range []string{"input_tokens", "cache_creation_tokens", "cache_read_tokens"} {
			n, err := strconv.ParseInt(data[key], 10, 64)
			if err != nil || n < 0 {
				return false
			}
			counts[i] = float64(n)
		}
		rate := 0.0
		if total := counts[0] + counts[1] + counts[2]; total > 0 {
			rate = counts[2] / total * 100
		}
		if !(rate < *s.CacheRateBelow) {
			return false
		}
	}
	if s.FirstTokenAboveMS != nil {
		n, err := strconv.ParseInt(data["first_token_ms"], 10, 64)
		if err != nil || n < 0 || n <= *s.FirstTokenAboveMS {
			return false
		}
	}
	if len(s.Models) > 0 && !slices.Contains(s.Models, data["model"]) {
		return false
	}
	if len(s.RequestTypes) > 0 && !slices.Contains(s.RequestTypes, data["request_type"]) {
		return false
	}
	if len(s.BillingModes) > 0 && !slices.Contains(s.BillingModes, data["billing_mode"]) {
		return false
	}
	if len(s.GroupIDs) > 0 {
		id, err := strconv.ParseInt(data["group_id"], 10, 64)
		if err != nil || !slices.Contains(s.GroupIDs, id) {
			return false
		}
	}
	return true
}
