package relay

import (
	"context"
	"encoding/json"
	"time"
)

// Stored with the verified event, before acknowledging the provider.
type taskNotice struct {
	Stage string    `json:"stage"`
	At    time.Time `json:"at"`
}

func (t *Tracker) scheduleNotification(id string) {
	t.activeMu.Lock()
	defer t.activeMu.Unlock()
	if t.ctx.Err() != nil || t.notifying[id] || !t.CallbackSnapshot().Enabled {
		return
	}
	t.notifying[id] = true
	t.wg.Add(1)
	go t.notifyTask(id)
}

// Serialize only this task's notifications. Never hold a generation slot or
// the task store lock while waiting for the user's endpoint.
func (t *Tracker) notifyTask(id string) {
	defer t.wg.Done()
	for {
		t.activeMu.Lock()
		task, ok := t.store.Get(id)
		if !ok || !task.noticeReady() || t.ctx.Err() != nil {
			delete(t.notifying, id)
			t.activeMu.Unlock()
			return
		}
		t.activeMu.Unlock()
		notice := task.Video.Inbox.Notifications[0]
		payload := t.noticePayload(task, notice)
		if payload != nil && !t.sendNotice(payload) && t.ctx.Err() == nil {
			t.logger.Printf("[mediad] user callback exhausted task=%s stage=%s", id, notice.Stage)
		}
		if t.ctx.Err() != nil || t.store.ackNotice(id, notice) != nil {
			t.activeMu.Lock()
			delete(t.notifying, id)
			t.activeMu.Unlock()
			return
		}
	}
}

func (task *Task) noticeReady() bool {
	if task.Video == nil || len(task.Video.Inbox.Notifications) == 0 {
		return false
	}
	stage := task.Video.Inbox.Notifications[0].Stage
	return stage == "accepted" || stage == "submit_unknown" || task.CallbackState == CallbackConfirmed
}

func (t *Tracker) noticePayload(task *Task, n taskNotice) []byte {
	data := map[string]any{"event": "task.notification", "task_id": task.ID, "user_id": task.UserID,
		"key_id": task.KeyID, "group_id": task.GroupID, "received_at": n.At, "status": n.Stage}
	switch n.Stage {
	case "completed", "failed":
		// Only the platform may determine the final outcome and issue download links.
		data["status"] = task.Status
		switch task.Status {
		case StatusSucceeded:
			if task.DownloadToken == "" || len(task.Files) == 0 || task.FilesAcknowledged {
				return nil
			}
			urls := make([]string, 0, len(task.Files))
			for _, f := range task.Files {
				urls = append(urls, t.platformDownloadURL(task, f))
			}
			data["urls"] = urls
		case StatusFailed:
			data["response_status"] = task.ResponseStatus
			data["error_message"] = task.ErrorMessage
		default:
			return nil
		}
	}
	b, _ := json.Marshal(data)
	return b
}

func (t *Tracker) sendNotice(payload []byte) bool {
	for _, delay := range []time.Duration{0, 2 * time.Second, 5 * time.Second, 15 * time.Second} {
		select {
		case <-t.ctx.Done():
			return false
		case <-time.After(delay):
		}
		select {
		case <-t.ctx.Done():
			return false
		case t.noticeSlots <- struct{}{}:
		}
		ctx, cancel := context.WithTimeout(t.ctx, 15*time.Second)
		code, _, err := t.deliverRaw(ctx, "task.notification", payload)
		cancel()
		<-t.noticeSlots
		if err == nil && code >= 200 && code < 300 {
			return true
		}
	}
	return false
}

func (s *MemoryStore) ackNotice(id string, notice taskNotice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := cloneTask(s.tasks[id])
	if task == nil || task.Video == nil {
		return nil
	}
	q := task.Video.Inbox.Notifications
	if len(q) == 0 || q[0] != notice {
		return nil
	}
	task.Video.Inbox.Notifications = q[1:]
	if err := s.persist(task); err != nil {
		return err
	}
	s.tasks[id] = task
	return nil
}
