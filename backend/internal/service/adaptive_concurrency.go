package service

import (
	"context"
	"encoding/json"
)

const SettingKeyAdaptiveConcurrency = "adaptive_concurrency"

// A zero range keeps each user's configured limit, including unlimited access.
type ConcurrencyRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

func (r ConcurrencyRange) Valid() bool {
	return r == (ConcurrencyRange{}) || r.Min > 0 && r.Max >= r.Min
}

type AdaptiveConcurrencySettings struct {
	ConcurrencyRange
	WindowSeconds     int `json:"window_seconds"`
	FastWindowSeconds int `json:"fast_window_seconds"`
	GrowthThreshold   int `json:"growth_threshold"`
	MinIncrement      int `json:"min_increment"`
	MaxIncrement      int `json:"max_increment"`
}

func defaultAdaptiveConcurrency() AdaptiveConcurrencySettings {
	return AdaptiveConcurrencySettings{
		WindowSeconds: 30, FastWindowSeconds: 5, GrowthThreshold: 10,
		MinIncrement: 50, MaxIncrement: 500,
	}
}

func (r AdaptiveConcurrencySettings) ValidTiming() bool {
	return r.FastWindowSeconds > 0 && r.FastWindowSeconds < r.WindowSeconds && r.WindowSeconds <= 600 && r.GrowthThreshold > 0
}

func (r AdaptiveConcurrencySettings) ValidIncrements() bool {
	return r.MinIncrement > 0 && r.MaxIncrement >= r.MinIncrement
}

func parseAdaptiveConcurrency(raw string) AdaptiveConcurrencySettings {
	// Keep defaults for fields absent in older configurations.
	defaults := defaultAdaptiveConcurrency()
	r := defaults
	if raw == "" || json.Unmarshal([]byte(raw), &r) != nil || !r.Valid() {
		return defaults
	}
	if !r.ValidTiming() {
		r.WindowSeconds, r.FastWindowSeconds, r.GrowthThreshold = defaults.WindowSeconds, defaults.FastWindowSeconds, defaults.GrowthThreshold
	}
	if !r.ValidIncrements() {
		r.MinIncrement, r.MaxIncrement = defaults.MinIncrement, defaults.MaxIncrement
	}
	return r
}

func (s *SettingService) AdaptiveConcurrency() AdaptiveConcurrencySettings {
	if r := s.adaptiveConcurrency.Load(); r != nil {
		return *r
	}
	return defaultAdaptiveConcurrency()
}

func (s *ConcurrencyService) AdaptiveConcurrency() ConcurrencyRange {
	if s != nil {
		if c, ok := s.cache.(interface{ AdaptiveConcurrency() ConcurrencyRange }); ok {
			return c.AdaptiveConcurrency()
		}
	}
	return ConcurrencyRange{}
}

// UserWithCurrentLimit is for responses only. Never mutate a cached user or
// turn a transient peak into a permanent administrator or redemption change.
func (s *ConcurrencyService) UserWithCurrentLimit(ctx context.Context, user *User) *User {
	r := s.AdaptiveConcurrency()
	if r.Min == 0 || user == nil {
		return user
	}
	loads, _ := s.GetUsersLoadBatch(ctx, []UserWithConcurrency{{ID: user.ID, MaxConcurrency: user.Concurrency}})
	view := *user
	view.ApplyConcurrencyRange(r, loads[user.ID])
	return &view
}

func (u *User) ApplyConcurrencyRange(r ConcurrencyRange, load *UserLoadInfo) {
	if r.Min == 0 {
		return
	}
	u.AdaptiveConcurrency = &r
	u.Concurrency = r.Min
	if load != nil && load.AdaptiveLimit > 0 {
		u.Concurrency = load.AdaptiveLimit
	}
}
