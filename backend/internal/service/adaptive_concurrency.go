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

func parseConcurrencyRange(raw string) ConcurrencyRange {
	var r ConcurrencyRange
	if json.Unmarshal([]byte(raw), &r) != nil || !r.Valid() {
		return ConcurrencyRange{}
	}
	return r
}

func (s *SettingService) AdaptiveConcurrency() ConcurrencyRange {
	if r := s.adaptiveConcurrency.Load(); r != nil {
		return *r
	}
	return ConcurrencyRange{}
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
