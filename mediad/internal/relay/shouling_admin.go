package relay

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

type videoRow struct {
	task           *Task
	UpstreamErrors []videoError `json:"upstream_errors,omitempty"`

	ID         string    `json:"task_id"`
	ProviderID string    `json:"upstream_task_id"`
	AccountID  int64     `json:"account_id"`
	Created    time.Time `json:"created_at"`
	State      string    `json:"state"`
	Generation string    `json:"generation"`
	Source     string    `json:"source"`
	Queries    int       `json:"queries"`
	Events     int       `json:"events"`
	Seconds    int       `json:"seconds"`
	Callback   string    `json:"callback_state"`
	Late       bool      `json:"late"`
	Reason     string    `json:"reason"`
}

func (h *ManagementHandler) videoOverview(w http.ResponseWriter, r *http.Request) {
	hooks := &h.tracker.hooks
	hooks.mu.RLock()
	var accounts []map[string]any
	for _, s := range hooks.keys {
		accounts = append(accounts, map[string]any{"account_id": s.AccountID, "enabled": s.Enabled, "healthy": s.healthy(), "last_event": s.LastEvent, "checked": s.Checked, "error": s.Error})
	}
	hooks.mu.RUnlock()
	sort.Slice(accounts, func(i, j int) bool { return accounts[i]["account_id"].(int64) < accounts[j]["account_id"].(int64) })
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows := make([]videoRow, 0)
	var notified, polled, late, unknown int
	now := h.now()
	h.store.mu.RLock()
	for _, task := range h.store.tasks {
		v := task.Video
		if v == nil {
			continue
		}
		if v.Subscribed {
			switch v.Source {
			case "callback":
				notified++
			case "poll":
				polled++
			}
		}
		if v.Inbox.Late {
			late++
		}
		state := v.Inbox.Status
		if v.Unknown && !v.Inbox.terminal() && (task.Status == StatusProcessing || task.Status == StatusRecoveryRequired) {
			state = "submit_unknown"
			unknown++
		}
		providerID := firstNonEmpty(task.UpstreamTaskID, v.Inbox.ProviderID)
		if !strings.Contains(task.ID, q) && !strings.Contains(providerID, q) {
			continue
		}
		if state == "" && providerID != "" {
			state = "accepted"
		}
		end := now
		if task.CompletedAt != nil {
			end = *task.CompletedAt
		}
		rows = append(rows, videoRow{task: task, ID: task.ID, ProviderID: providerID, AccountID: task.AccountID, Created: task.CreatedAt, State: state, Generation: task.Status, Source: v.Source, Queries: v.Queries, Events: len(v.Inbox.IDs), Seconds: int(end.Sub(task.CreatedAt).Seconds()), Callback: task.CallbackState, Late: v.Inbox.Late, Reason: task.ErrorCode})
	}
	h.store.mu.RUnlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Created.After(rows[j].Created) })
	rows = rows[:min(len(rows), 100)]
	// Only access diagnostics for visible rows, outside the store lock.
	for i := range rows {
		rows[i].UpstreamErrors = h.store.videoErrors(rows[i].task)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"accounts": accounts, "tasks": rows, "notified": notified, "polled": polled, "late": late, "unknown": unknown})
}
