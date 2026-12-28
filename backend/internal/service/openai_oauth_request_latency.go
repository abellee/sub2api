package service

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// One upstream HTTP attempt or one WS response.create, never a socket lifetime.
type OAuthRequestLatency struct {
	Sequence        uint64    `json:"sequence"`
	RequestID       string    `json:"request_id,omitempty"`
	Transport       string    `json:"transport"`
	StartedAt       time.Time `json:"started_at"`
	Active          bool      `json:"active"`
	ElapsedMS       int64     `json:"elapsed_ms"`
	FirstResponseMS *int64    `json:"first_response_ms,omitempty"`
}

type oauthRequestTimer struct {
	OAuthRequestLatency
	monitor *oauthConnectionMonitor
	account *oauthAccountConnections
	first   sync.Once
}

func (m *oauthConnectionMonitor) newRequestLocked(ctx context.Context, a *oauthAccountConnections, transport string) *oauthRequestTimer {
	id, _ := ctx.Value(ctxkey.ClientRequestID).(string)
	m.sequence++
	r := &oauthRequestTimer{
		OAuthRequestLatency: OAuthRequestLatency{Sequence: m.sequence, RequestID: id, Transport: transport, StartedAt: time.Now(), Active: true},
		monitor:             m, account: a,
	}
	if a.active == nil {
		a.active = make(map[uint64]*oauthRequestTimer)
	}
	a.active[r.Sequence] = r
	return r
}

func (s *OpenAIGatewayService) startOAuthWSTurn(ctx context.Context, account *Account) *oauthRequestTimer {
	if !account.IsOpenAIOAuth() {
		return nil
	}
	m := &s.oauthConnections
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.accountLocked(account.ID, time.Now())
	return m.newRequestLocked(ctx, a, "WS")
}

func (r *oauthRequestTimer) firstResponse() {
	if r == nil {
		return
	}
	r.first.Do(func() {
		ms := time.Since(r.StartedAt).Milliseconds()
		r.monitor.mu.Lock()
		r.FirstResponseMS = &ms
		r.monitor.mu.Unlock()
	})
}

func (r *oauthRequestTimer) finish() {
	if r == nil {
		return
	}
	r.monitor.mu.Lock()
	defer r.monitor.mu.Unlock()
	r.finishLocked()
}

func (r *oauthRequestTimer) finishLocked() {
	a := r.account
	delete(a.active, r.Sequence)
	r.Active = false
	r.ElapsedMS = time.Since(r.StartedAt).Milliseconds()
	const keep = 5
	if len(a.recent) == keep {
		copy(a.recent, a.recent[1:])
		a.recent = a.recent[:keep-1]
	}
	a.recent = append(a.recent, r.OAuthRequestLatency)
}

// Copy while locked. Sorting and encoding must not block forwarding.
func (s *OpsService) OAuthRequestLatencies(accountID int64) []OAuthRequestLatency {
	rows := []OAuthRequestLatency{}
	if s.openAIGatewayService == nil {
		return rows
	}
	m := &s.openAIGatewayService.oauthConnections
	m.mu.Lock()
	running := 0
	if a := m.accounts[accountID]; a != nil {
		now := time.Now()
		running = len(a.active)
		rows = make([]OAuthRequestLatency, 0, running+len(a.recent))
		for _, r := range a.active {
			item := r.OAuthRequestLatency
			item.ElapsedMS = now.Sub(item.StartedAt).Milliseconds()
			rows = append(rows, item)
		}
		for i := len(a.recent) - 1; i >= 0; i-- {
			rows = append(rows, a.recent[i])
		}
	}
	m.mu.Unlock()
	sort.Slice(rows[:running], func(i, j int) bool { return rows[i].Sequence < rows[j].Sequence })
	return rows
}
