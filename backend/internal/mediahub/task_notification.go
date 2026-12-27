package mediahub

import (
	"net/http"
	"time"
)

// An authenticated provider stage, separate from billing and usage.
type TaskNotification struct {
	TaskID, Status         string
	UserID, KeyID, GroupID int64
	ReceivedAt             time.Time
	URLs                   []string
	State                  []byte
}

func (s *SettleServer) receiveNotification(w http.ResponseWriter, r *http.Request, ev settleEvent, body []byte) {
	n := TaskNotification{TaskID: ev.TaskID, Status: ev.Status, UserID: parseID(ev.UserID), KeyID: parseID(ev.KeyID), GroupID: parseID(ev.GroupID), ReceivedAt: ev.ReceivedAt, URLs: ev.URLs, State: body}
	if !safeTaskID.MatchString(n.TaskID) || n.UserID <= 0 || n.ReceivedAt.IsZero() {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch n.Status {
	case "submit_unknown", "accepted", "succeeded", "failed":
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if s.Notify == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	key := "notify:" + n.TaskID + ":" + n.Status
	s.mu.Lock()
	if s.processing[key] {
		s.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return
	}
	if ts, seen := s.seen[key]; seen && time.Since(ts) < s.dedupTTL {
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.processing[key] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.processing, key); s.mu.Unlock() }()
	if err := s.Notify(r.Context(), n); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	s.markProcessed(key)
	w.WriteHeader(http.StatusNoContent)
}
