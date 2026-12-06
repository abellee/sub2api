package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
)

func TestAdminAirdropStatus(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, lottery.Beijing())
	before, after := now.Add(-time.Hour), now.Add(time.Hour)
	zero, stock := int64(0), int64(5)
	c := lottery.AirdropConfig{Enabled: true, Mode: "once", Date: "2026-12-07", StartTime: "09:00", EndTime: "18:00"}
	for _, tc := range []struct {
		name       string
		config     lottery.AirdropConfig
		start, end *time.Time
		remaining  *int64
		want       string
	}{
		{"active", c, &before, &after, &stock, "active"},
		{"random run waits for its selected time", c, &after, &after, &stock, "pending"},
		{"start boundary", c, &now, &after, &stock, "active"},
		{"end boundary", c, &before, &now, &stock, "ended"},
		{"exhausted", c, &before, &after, &zero, "exhausted"},
		{"unlimited stock", c, &before, &after, nil, "active"},
		{"unscheduled", c, nil, nil, &stock, "pending"},
		{"disabled", lottery.AirdropConfig{}, &before, &after, &stock, "disabled"},
		{"past single run", lottery.AirdropConfig{Enabled: true, Mode: "once", Date: "2026-12-06", StartTime: "09:00", EndTime: "18:00"}, nil, nil, nil, "ended"},
		{"daily ended today", lottery.AirdropConfig{Enabled: true, Mode: "daily", StartTime: "09:00", EndTime: "11:00"}, nil, nil, nil, "ended"},
		{"daily waiting tonight", lottery.AirdropConfig{Enabled: true, Mode: "daily", StartTime: "22:00", EndTime: "02:00"}, nil, nil, nil, "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, adminAirdropStatus(tc.config, tc.start, tc.end, tc.remaining, now))
		})
	}
}
