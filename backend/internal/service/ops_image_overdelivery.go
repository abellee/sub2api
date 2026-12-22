package service

import (
	"context"
	"time"
)

// A successful image request can have excess output without an upstream error.
type ImageOverdelivery struct {
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	UserID        int64     `json:"user_id"`
	RequestID     string    `json:"request_id"`
	GroupID       *int64    `json:"group_id"`
	AccountID     int64     `json:"account_id"`
	Model         string    `json:"model"`
	Requested     int       `json:"requested"`
	Returned      int       `json:"returned"`
	Billed        *int      `json:"billed"`
	Excess        int       `json:"excess"`
	EstimatedCost *float64  `json:"estimated_cost"`
}

type ImageOverdeliveryAccount struct {
	AccountID     int64    `json:"account_id"`
	Name          string   `json:"name"`
	Requests      int      `json:"requests"`
	Excess        int      `json:"excess"`
	EstimatedCost *float64 `json:"estimated_cost"`
}

type ImageOverdeliveryList struct {
	Accounts []ImageOverdeliveryAccount `json:"accounts"`
	Items    []ImageOverdelivery        `json:"items"`
}

func (s *OpsService) ListImageOverdeliveries(ctx context.Context, filter *OpsErrorLogFilter) (*ImageOverdeliveryList, error) {
	if err := s.RequireMonitoringEnabled(ctx); err != nil {
		return nil, err
	}
	return s.opsRepo.ListImageOverdeliveries(ctx, filter)
}
