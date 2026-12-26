package service

import (
	"context"
	"errors"
	"sort"
	"strings"
)

type MonitorUser struct {
	UserID       int64  `json:"user_id"`
	DisplayName  string `json:"display_name"`
	CurrentInUse int    `json:"current_in_use"`
}

type MonitorUserSnapshot struct {
	Enabled bool          `json:"enabled"`
	Users   []MonitorUser `json:"users"`
}

type MonitorConcurrencyReader interface {
	MonitorUserCounts(ctx context.Context) (map[int64]int, error)
}

type MonitorIdentityReader interface {
	MonitorUserIdentities(ctx context.Context, ids []int64) ([]User, error)
}

func (s *OpsService) MonitorUserConcurrency(ctx context.Context) (*MonitorUserSnapshot, error) {
	out := &MonitorUserSnapshot{Enabled: s.IsRealtimeMonitoringEnabled(ctx), Users: []MonitorUser{}}
	if !out.Enabled {
		return out, nil
	}
	repo, ok := s.userRepo.(MonitorIdentityReader)
	if !ok || s.concurrencyService == nil {
		return nil, errors.New("monitor user data unavailable")
	}
	reader, ok := s.concurrencyService.cache.(MonitorConcurrencyReader)
	if !ok {
		return nil, errors.New("monitor concurrency unavailable")
	}
	counts, err := reader.MonitorUserCounts(ctx)
	if err != nil {
		return nil, err
	}
	if len(counts) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	users, err := repo.MonitorUserIdentities(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		name := strings.TrimSpace(u.Notes)
		if name == "" {
			name = MaskEmail(u.Email)
		}
		out.Users = append(out.Users, MonitorUser{UserID: u.ID, DisplayName: name, CurrentInUse: counts[u.ID]})
	}
	sort.Slice(out.Users, func(i, j int) bool {
		a, b := out.Users[i], out.Users[j]
		if a.CurrentInUse == b.CurrentInUse {
			return a.UserID < b.UserID
		}
		return a.CurrentInUse > b.CurrentInUse
	})
	return out, nil
}
