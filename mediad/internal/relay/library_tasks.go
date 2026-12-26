package relay

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type libraryTask struct {
	TaskID      string          `json:"task_id"`
	Model       string          `json:"model"`
	Kind        string          `json:"kind"`
	CreatedAt   time.Time       `json:"created_at"`
	CompletedAt *time.Time      `json:"completed_at"`
	Status      string          `json:"status"`
	Progress    *float64        `json:"progress"`
	Files       []libraryOutput `json:"files,omitempty"`
}

type libraryOutput struct {
	FileID    string     `json:"file_id"`
	Remote    bool       `json:"remote"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Store updates replace snapshots. Keep references only for this owner and do
// sorting and disk checks outside the lock. Refreshes look up active IDs directly.
func (s *MemoryStore) librarySnapshots(owner string, ids []string) []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Task
	add := func(t *Task) {
		if t != nil && t.UserID == owner && !(t.Status == StatusSucceeded && t.FilesAcknowledged) {
			out = append(out, t)
		}
	}
	if len(ids) > 0 {
		for _, id := range ids {
			add(s.tasks[id])
		}
	} else {
		for _, t := range s.tasks {
			add(t)
		}
	}
	return out
}

func libraryCursor(t *Task) string {
	return t.CreatedAt.UTC().Format("20060102150405.000000000") + "_" + t.ID
}

func (h *ManagementHandler) handleLibraryTasks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID int64    `json:"user_id"`
		Kind   string   `json:"kind"`
		After  string   `json:"after"`
		IDs    []string `json:"ids"`
	}
	if err := decodeJSONBody(w, r, &in, 16384); err != nil || in.UserID <= 0 || len(in.IDs) > 50 {
		writeError(w, 400, "bad_request", "provide an owner and at most 50 task IDs")
		return
	}
	if h.tracker.stager == nil {
		writeError(w, 503, "storage_unavailable", "media storage unavailable")
		return
	}
	tasks := h.store.librarySnapshots(strconv.FormatInt(in.UserID, 10), in.IDs)
	slices.SortFunc(tasks, func(a, b *Task) int {
		if order := b.CreatedAt.Compare(a.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(b.ID, a.ID)
	})
	items := make([]libraryTask, 0, 50)
	next := ""
	for i, t := range tasks {
		if in.After != "" && libraryCursor(t) >= in.After {
			continue
		}
		row := libraryTask{TaskID: t.ID, Model: t.Model, Kind: "image", CreatedAt: t.CreatedAt, Status: t.Status, Progress: t.progress()}
		if h.tracker.isVideoTask(t) {
			row.Kind = "video"
		}
		switch t.Status {
		case StatusSucceeded:
			if t.CallbackState != CallbackConfirmed {
				row.Status = StatusDownloading
				break
			}
			for _, f := range t.Files {
				kind, _, _ := strings.Cut(f.ContentType, "/")
				if kind != "image" && kind != "video" || in.Kind != "" && in.Kind != kind {
					continue
				}
				if ok, expiry := h.libraryAvailability(t, f); ok {
					row.Files = append(row.Files, libraryOutput{f.ID, f.Remote, expiry})
					row.Kind = kind
				}
			}
			if len(row.Files) == 0 {
				continue
			}
			row.CompletedAt = t.CompletedAt
		case StatusFailed, StatusInterrupted:
			row.CompletedAt = t.CompletedAt
		}
		if in.Kind != "" && in.Kind != row.Kind {
			continue
		}
		items = append(items, row)
		if len(items) == 50 {
			if i+1 < len(tasks) {
				next = libraryCursor(t)
			}
			break
		}
	}
	writeJSON(w, 200, map[string]any{"tasks": items, "next_cursor": next})
}
