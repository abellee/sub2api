package relay

import (
	"cmp"
	"context"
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

// Keep one page of recent creations only for owners who opened the library.
// A cursor can be shared by several tabs without consuming another tab's updates.
type libraryFeed struct {
	ids      []string
	changed  chan struct{}
	lastSeen time.Time
}

// Called under the store lock after the task has been persisted.
func (s *MemoryStore) notifyLibrary(t *Task) {
	if feed := s.libraries[t.UserID]; feed != nil {
		feed.ids = append(feed.ids, t.ID)
		if len(feed.ids) > 51 {
			feed.ids = feed.ids[1:]
		}
		close(feed.changed)
		feed.changed = make(chan struct{})
	}
}

// Register before reading the first page so a concurrent creation cannot be missed.
func (s *MemoryStore) openLibrary(owner string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	feed := s.libraries[owner]
	if feed == nil {
		feed = &libraryFeed{ids: []string{strconv.FormatInt(time.Now().UnixNano(), 36)}, changed: make(chan struct{})}
		s.libraries[owner] = feed
	}
	feed.lastSeen = time.Now()
	return feed.ids[len(feed.ids)-1]
}

// An empty cursor asks the client to reload after a restart or a gap of over 50 tasks.
func (s *MemoryStore) waitLibrary(ctx context.Context, owner, cursor string) ([]string, string) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	for {
		s.mu.Lock()
		feed := s.libraries[owner]
		if feed == nil {
			s.mu.Unlock()
			return nil, ""
		}
		feed.lastSeen = time.Now()
		last := feed.ids[len(feed.ids)-1]
		if last != cursor {
			defer s.mu.Unlock()
			i := slices.Index(feed.ids, cursor)
			if i < 0 {
				return nil, ""
			}
			return slices.Clone(feed.ids[i+1:]), last
		}
		changed := feed.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, cursor
		}
	}
}

// Sort references first so one library page reads only the historical
// records it needs, without holding the store lock during disk access.
type libraryEntry struct {
	id      string
	created time.Time
	task    *Task
}

func (s *MemoryStore) librarySnapshots(owner string, ids []string, kind string) []libraryEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []libraryEntry
	add := func(t *Task) {
		if t != nil && t.UserID == owner && !(t.Status == StatusSucceeded && t.FilesAcknowledged) {
			out = append(out, libraryEntry{t.ID, t.CreatedAt, t})
		}
	}
	images := s.history.byOwner[owner]
	if kind != "" && kind != "image" {
		images = nil
	}
	if len(ids) > 0 {
		for _, id := range ids {
			if created, ok := images[id]; ok {
				out = append(out, libraryEntry{id, created, nil})
			} else {
				add(s.tasks[id])
			}
		}
	} else {
		for _, t := range s.tasks {
			add(t)
		}
		for id, created := range images {
			out = append(out, libraryEntry{id, created, nil})
		}
	}
	return out
}

func (e libraryEntry) cursor() string {
	return e.created.UTC().Format("20060102150405.000000000") + "_" + e.id
}

func (h *ManagementHandler) handleLibraryTasks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID int64    `json:"user_id"`
		Kind   string   `json:"kind"`
		After  string   `json:"after"`
		IDs    []string `json:"ids"`
		Watch  string   `json:"watch"`
	}
	if err := decodeJSONBody(w, r, &in, 16384); err != nil || in.UserID <= 0 || len(in.IDs) > 50 {
		writeError(w, 400, "bad_request", "provide an owner and at most 50 task IDs")
		return
	}
	if h.tracker.stager == nil {
		writeError(w, 503, "storage_unavailable", "media storage unavailable")
		return
	}
	owner := strconv.FormatInt(in.UserID, 10)
	cursor := ""
	if in.Watch != "" {
		in.IDs, cursor = h.store.waitLibrary(r.Context(), owner, in.Watch)
		if len(in.IDs) == 0 {
			writeJSON(w, 200, map[string]any{"tasks": []libraryTask{}, "watch_cursor": cursor})
			return
		}
	} else if len(in.IDs) == 0 && in.After == "" {
		cursor = h.store.openLibrary(owner)
	}
	tasks := h.store.librarySnapshots(owner, in.IDs, in.Kind)
	slices.SortFunc(tasks, func(a, b libraryEntry) int {
		if order := b.created.Compare(a.created); order != 0 {
			return order
		}
		return cmp.Compare(b.id, a.id)
	})
	items := make([]libraryTask, 0, 50)
	next := ""
	for i, entry := range tasks {
		if in.After != "" && entry.cursor() >= in.After {
			continue
		}
		t := entry.task
		if t == nil {
			var err error
			t, err = h.store.snapshot(entry.id)
			if err != nil {
				writeError(w, 503, "task_store_failed", "cannot read historical image")
				return
			}
			if t == nil || t.UserID != owner || t.FilesAcknowledged {
				continue
			}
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
				next = entry.cursor()
			}
			break
		}
	}
	writeJSON(w, 200, map[string]any{"tasks": items, "next_cursor": next, "watch_cursor": cursor})
}
