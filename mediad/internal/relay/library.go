package relay

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

type libraryRef struct {
	TaskID string `json:"task_id"`
	FileID string `json:"file_id"`
}

// These endpoints are called by the main site after checking its user records.
func (h *ManagementHandler) handleLibrary(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID int64        `json:"user_id"`
		Files  []libraryRef `json:"files"`
	}
	if err := decodeJSONBody(w, r, &in, 16384); err != nil || in.UserID <= 0 || len(in.Files) == 0 || len(in.Files) > 50 {
		writeError(w, 400, "bad_request", "provide an owner and 1 to 50 files")
		return
	}
	if h.tracker.stager == nil {
		writeError(w, 503, "storage_unavailable", "media storage unavailable")
		return
	}
	owner := strconv.FormatInt(in.UserID, 10)
	out := make([]map[string]any, 0, len(in.Files))
	for _, ref := range in.Files {
		item := map[string]any{"task_id": ref.TaskID, "file_id": ref.FileID, "available": false}
		task, err := h.store.snapshot(ref.TaskID)
		if err != nil {
			writeError(w, 503, "task_store_failed", "cannot read task")
			return
		}
		if task == nil {
			// An already collected task is also an idempotent deletion success.
			item["deleted"] = true
		} else if task.UserID != owner {
			item["deleted"] = false
		} else if r.URL.Path == "/management/files/delete" {
			err := h.store.deleteResultFile(ref.TaskID, ref.FileID, owner, h.tracker.stager.Root)
			item["deleted"] = err == nil
			item["busy"] = errors.Is(err, errDownloadProtected)
		} else if task.Status == StatusSucceeded && task.CallbackState == CallbackConfirmed && !task.FilesAcknowledged {
			for _, file := range task.Files {
				if file.ID == ref.FileID {
					available, expiry := h.libraryAvailability(task, file)
					item["available"] = available
					item["remote"] = file.Remote
					if expiry != nil {
						item["expires_at"] = expiry
					}
					break
				}
			}
		}
		out = append(out, item)
	}
	writeJSON(w, 200, map[string]any{"files": out})
}

func (h *ManagementHandler) libraryAvailability(task *Task, file ResultFile) (bool, *time.Time) {
	name := file.ID
	if file.Remote {
		name += ".remote"
	}
	_, err := os.Stat(filepath.Join(h.tracker.stager.Root, task.ID, name))
	if !file.Remote && h.Settings != nil && task.CompletedAt != nil {
		minutes := h.Settings.FileRetentionMinutes()
		if minutes > 0 && int64(minutes) <= int64((1<<63-1)/time.Minute) {
			expiry := task.CompletedAt.Add(time.Duration(minutes) * time.Minute)
			return err == nil, &expiry
		}
	}
	return err == nil, nil
}

func (s *MemoryStore) deleteResultFile(taskID, fileID, owner, root string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, err := s.lookupLocked(taskID)
	if err != nil {
		return err
	}
	if prev == nil || prev.UserID != owner || prev.Status != StatusSucceeded || prev.CallbackState != CallbackConfirmed {
		return fmt.Errorf("file is not ready or belongs to another user")
	}
	if root == "" || taskID == "." || taskID == ".." || filepath.Base(taskID) != taskID {
		return fmt.Errorf("invalid media path")
	}
	task := cloneTask(prev)
	index := slices.IndexFunc(task.Files, func(f ResultFile) bool { return f.ID == fileID })
	if index < 0 && !slices.Contains(task.DeletedFileIDs, fileID) && !task.FilesAcknowledged {
		return fmt.Errorf("unknown file")
	}
	if fileID == "" || fileID == "." || fileID == ".." || filepath.Base(fileID) != fileID {
		return fmt.Errorf("invalid media path")
	}
	// Explicit user deletion skips retry grace, but never interrupts an active transfer.
	if p := s.downloads[taskID][fileID]; p != nil && p.active > 0 {
		return errDownloadProtected
	}
	for _, name := range []string{fileID, fileID + ".json", fileID + ".remote"} {
		if err := os.Remove(filepath.Join(root, taskID, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	s.upstream.removeFile(taskID, fileID)
	if index >= 0 {
		delete(task.VideoArchives, fileID)
		task.Files = slices.Delete(task.Files, index, index+1)
	}
	if !slices.Contains(task.DeletedFileIDs, fileID) {
		task.DeletedFileIDs = append(task.DeletedFileIDs, fileID)
	}
	task.Response, task.Result = nil, nil
	task.ResponseData, task.ResultData = nil, nil
	task.ResponseSummary = nil
	if len(task.Files) == 0 {
		task.FilesAcknowledged = true
	}
	if err := s.persist(task); err != nil {
		return err
	}
	s.history.remove(taskID)
	s.tasks[taskID] = task
	s.onDirty()
	return nil
}
