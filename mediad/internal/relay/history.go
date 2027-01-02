package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The task JSON remains authoritative. These indexes are rebuilt at startup.
// Only remote images with no remaining background work can leave the active map.
type imageHistory struct {
	byID    map[string]imageRef
	byOwner map[string]map[string]time.Time
	byKey   map[string]string
}

type imageRef struct {
	owner string
	key   string
}

func (s *MemoryStore) indexImage(t *Task, now time.Time) bool {
	if s.root == "" || t.Status != StatusSucceeded || t.CallbackState != CallbackConfirmed ||
		t.CompletedAt == nil || now.Before(t.queryExpires()) || t.FilesAcknowledged || len(t.Files) == 0 ||
		t.Video != nil || len(t.VideoArchives) > 0 || t.Schema == nil || usageUnit(t.Schema) == UnitSecond {
		return false
	}
	for _, f := range t.Files {
		if !f.Remote || !strings.HasPrefix(f.ContentType, "image/") {
			return false
		}
	}
	h := &s.history
	if h.byID == nil {
		h.byID = make(map[string]imageRef)
		h.byOwner = make(map[string]map[string]time.Time)
		h.byKey = make(map[string]string)
	}
	h.byID[t.ID] = imageRef{t.UserID, t.IdempotencyKey}
	if h.byOwner[t.UserID] == nil {
		h.byOwner[t.UserID] = make(map[string]time.Time)
	}
	h.byOwner[t.UserID][t.ID] = t.CreatedAt
	if t.IdempotencyKey != "" {
		h.byKey[t.IdempotencyKey] = t.ID
	}
	return true
}

func (h *imageHistory) remove(id string) {
	ref, ok := h.byID[id]
	if !ok {
		return
	}
	delete(h.byID, id)
	delete(h.byOwner[ref.owner], id)
	if len(h.byOwner[ref.owner]) == 0 {
		delete(h.byOwner, ref.owner)
	}
	if ref.key != "" {
		delete(h.byKey, ref.key)
	}
}

// Call under s.mu. Reads of historical tasks never populate the active map.
func (s *MemoryStore) lookupLocked(id string) (*Task, error) {
	if t := s.tasks[id]; t != nil {
		return t, nil
	}
	if _, ok := s.history.byID[id]; !ok {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(s.root, id+".json"))
	var t Task
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	if err == nil && t.ID != id {
		err = fmt.Errorf("invalid task filename")
	}
	if err != nil {
		log.Printf("[mediad] read historical image %s: %v", id, err)
		return nil, err
	}
	return &t, nil
}

// Updates replace task pointers. Readers can keep a snapshot after releasing the lock.
func (s *MemoryStore) snapshot(id string) (*Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lookupLocked(id)
}

func (s *MemoryStore) hasTasks(retainedOnly bool) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.history.byID) > 0 {
		return true
	}
	for _, t := range s.tasks {
		if !retainedOnly || !t.FilesAcknowledged {
			return true
		}
	}
	return false
}

// Resume and reconciliation only need unconfirmed tasks and outstanding notifications.
func (s *MemoryStore) pendingWork(notifications bool) []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Task
	for _, t := range s.tasks {
		if t.CallbackState != CallbackConfirmed && (!notifications || t.CallbackState != CallbackExhausted) ||
			notifications && t.Video != nil && len(t.Video.Inbox.Notifications) > 0 {
			out = append(out, cloneTask(t))
		}
	}
	return out
}

// Stream the directory in batches. Workers reuse a small buffer for current
// snapshots. Legacy entries with inline payloads use the streaming migration.
func (s *MemoryStore) loadTasks() error {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	jobs := make(chan string, 128)
	var wg sync.WaitGroup
	now := time.Now()
	for range 4 {
		wg.Go(func() {
			buf := make([]byte, 64<<10)
			for id := range jobs {
				t, err := s.loadTask(id, buf)
				if err != nil {
					cancel(fmt.Errorf("read task %s: %w", id, err))
					return
				}
				s.mu.Lock()
				if !s.indexImage(t, now) {
					s.tasks[id] = t
				}
				s.mu.Unlock()
			}
		})
	}
	err := readEntries(ctx, s.root, func(e os.DirEntry) error {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			return nil
		}
		select {
		case jobs <- id:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	close(jobs)
	wg.Wait()
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if err == nil {
		log.Printf("[mediad] loaded %d task records and indexed %d historical images", len(s.tasks), len(s.history.byID))
	}
	return err
}

func (s *MemoryStore) loadTask(id string, buf []byte) (*Task, error) {
	path := filepath.Join(s.root, id+".json")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	n, err := io.ReadFull(f, buf)
	f.Close()
	if err == io.ErrUnexpectedEOF {
		var t Task
		if err = json.Unmarshal(buf[:n], &t); err != nil {
			return nil, err
		}
		if t.ID != id {
			return nil, fmt.Errorf("invalid task filename")
		}
		if t.Response == nil && t.Result == nil && t.Request == nil && t.RequestData == nil {
			return &t, nil
		}
	} else if err != nil {
		return nil, err
	}
	return s.readTask(path, id)
}
