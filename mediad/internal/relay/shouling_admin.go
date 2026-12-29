package relay

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

type videoRow struct {
	UpstreamErrors   []videoError `json:"upstream_errors,omitempty"`
	RequestedSeconds float64      `json:"requested_seconds,omitempty"`
	UsageSeconds     float64      `json:"usage_seconds,omitempty"`
	DurationSource   string       `json:"duration_source,omitempty"`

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
	type match struct {
		task              *Task
		providerID, state string
	}
	var matches []match
	var notified, polled, late, unknown int
	now := h.now()
	h.store.mu.RLock()
	for _, task := range h.store.tasks {
		v := task.Video
		providerID, state := task.UpstreamTaskID, "untracked"
		if v != nil {
			providerID = firstNonEmpty(providerID, v.Inbox.ProviderID)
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
			state = v.Inbox.Status
			if v.Unknown && !v.Inbox.terminal() && (task.Status == StatusProcessing || task.Status == StatusRecoveryRequired) {
				state = "submit_unknown"
				unknown++
			} else if state == "" && providerID != "" {
				state = "accepted"
			}
		}
		if !strings.Contains(task.ID, q) && !strings.Contains(providerID, q) {
			continue
		}
		if v != nil || h.tracker.isVideoTask(task) {
			matches = append(matches, match{task, providerID, state})
		}
	}
	h.store.mu.RUnlock()
	sort.Slice(matches, func(i, j int) bool { return matches[i].task.CreatedAt.After(matches[j].task.CreatedAt) })
	matches = matches[:min(len(matches), 100)]
	rows := make([]videoRow, 0, len(matches))
	for _, m := range matches {
		task := m.task
		end := now
		if task.CompletedAt != nil {
			end = *task.CompletedAt
		}
		row := videoRow{
			ID: task.ID, ProviderID: m.providerID, AccountID: task.AccountID, Created: task.CreatedAt,
			State: m.state, Generation: task.Status, Callback: task.CallbackState, Reason: task.ErrorCode,
			Seconds: int(end.Sub(task.CreatedAt).Seconds()), RequestedSeconds: videoSeconds(task.Parameters["duration"]),
			UpstreamErrors: h.store.videoErrors(task),
		}
		if v := task.Video; v != nil {
			row.Source, row.Queries, row.Events, row.Late = v.Source, v.Queries, len(v.Inbox.IDs), v.Inbox.Late
		}
		if u := task.Usage; u != nil && u.Unit == UnitSecond {
			row.UsageSeconds, row.DurationSource = u.Quantity, task.DurationSource
			switch {
			case task.ManualSettlement != nil && task.ManualSettlement.Seconds > 0:
				row.DurationSource = "manual"
			case u.VideoTotalSeconds > 0:
				row.UsageSeconds = u.VideoTotalSeconds
				row.DurationSource = "bill"
			}
		}
		rows = append(rows, row)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"accounts": accounts, "tasks": rows, "notified": notified, "polled": polled, "late": late, "unknown": unknown})
}
