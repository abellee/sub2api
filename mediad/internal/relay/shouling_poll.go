package relay

import (
	"net/http"
	"strconv"
	"time"
)

func videoRetryAfter(now time.Time, header string) time.Time {
	if sec, err := strconv.ParseUint(header, 10, 32); err == nil {
		return now.Add(time.Duration(sec) * time.Second)
	}
	if at, err := http.ParseTime(header); err == nil && at.After(now) {
		return at
	}
	return now.Add(5 * time.Second)
}

func (v *videoWatch) pending() bool { return v.Inbox.Status != v.Handled }

func (t *Tracker) videoDue(task *Task, normal time.Duration, deadline time.Time) time.Time {
	v := task.Video
	base := v.LastQuery
	if base.IsZero() {
		base = task.PollStartedAt
	}
	if v.pendingTerminal() {
		return time.Time{}
	}
	if task.Status == StatusRecoveryRequired {
		since := task.CreatedAt
		if task.RecoveryAt != nil {
			since = *task.RecoveryAt
		}
		if base.Before(since) {
			base = since
		}
		if v.Dormant {
			return time.Time{}
		}
		interval := t.recoveryPollInterval()
		if interval <= 0 {
			interval = recoveryLifetime
		}
		due := base.Add(interval)
		if due.After(since.Add(recoveryLifetime)) {
			return since.Add(recoveryLifetime)
		}
		return due
	}
	if v.RetryAt != nil && v.Queries == 0 {
		return *v.RetryAt
	}
	if v.Unknown {
		waits := [...]int{5, 10, 20, 30, 60}
		normal = time.Duration(waits[min(v.Queries, len(waits)-1)]) * time.Second
	} else if v.Subscribed && t.hooks.get(v.Key).healthy() && !v.Inbox.terminal() {
		normal = time.Minute
	} else if v.Queries == 0 {
		return time.Time{}
	}
	due := base.Add(normal)
	if due.After(deadline) {
		return deadline
	}
	return due
}
func (task *Task) videoWindowEnabled() bool {
	return task.Video != nil && task.Video.Subscribed && task.autoQuery()
}

// Extending the wait invalidates a final check made before the new deadline.
func (task *Task) videoChecked(window time.Duration) bool {
	return task.Video.FinalChecked && !task.Video.LastQuery.Before(task.CreatedAt.Add(window))
}

func (v *videoWatch) pendingTerminal() bool { return v.pending() && v.Inbox.terminal() }

// One task worker handles both notifications and timer queries. A notification
// only wakes the worker; it never supplies usage, a file URL or a settlement.
func (t *Tracker) prepareVideoQuery(task *Task, normal time.Duration, deadline time.Time, settings <-chan struct{}) (proceed, again bool) {
	v := task.Video
	now := t.now()
	if task.ErrorCode == "lookup_conflict" {
		return true, false
	}
	videoWindow := t.store.videoWindow()
	if !task.autoQuery() || task.videoChecked(videoWindow) {
		return false, false
	}
	if v.pending() {
		if task.UpstreamTaskID != "" && task.UpstreamTaskID != v.Inbox.ProviderID {
			t.reviewLookup(task, "callback task ID differs from creation receipt")
			return false, false
		}
		task.acceptProviderID(v.Inbox.ProviderID)
		v.RetryAt = nil
		v.Unknown = v.Inbox.Status == "submit_unknown"
		if !v.Inbox.terminal() {
			v.Handled = v.Inbox.Status
			return false, t.saveResult(task)
		}
	}
	recovering := task.Status == StatusRecoveryRequired
	final := recovering && task.videoWindowEnabled() && !now.Before(task.CreatedAt.Add(videoWindow))
	if recovering && !final {
		if task.RecoveryAt != nil && !now.Before(task.RecoveryAt.Add(recoveryLifetime)) && !v.Dormant {
			if !task.videoWindowEnabled() {
				return false, false
			}
			v.Dormant = true
			task.Request, task.RequestData = nil, nil
			task.Response, task.ResponseData, task.ResponseSummary = nil, nil, nil
			v.RetryAt = nil
			return false, t.saveResult(task)
		}
		if v.Dormant && !v.pendingTerminal() && (!v.Inbox.terminal() || now.Before(v.LastQuery.Add(5*time.Minute))) {
			return false, false
		}
	}
	due := t.videoDue(task, normal, deadline)
	if !final && due.After(now) {
		if recovering {
			return false, false
		}
		if v.RetryAt != nil && due.After(deadline) {
			v.RetryAt = nil
			return false, t.saveResult(task)
		}
		t.activeMu.Lock()
		wake := t.videoWake[task.ID]
		t.activeMu.Unlock()
		timer := time.NewTimer(due.Sub(now))
		defer timer.Stop()
		select {
		case <-t.ctx.Done():
			return false, false
		case <-wake:
		case <-settings:
		case <-timer.C:
		}
		return false, true
	}
	v.Handled = v.Inbox.Status
	v.FinalChecked = false
	v.Queries++
	v.LastQuery = now
	return true, false
}

func (t *Tracker) retryUnstarted(task *Task, schema *Schema) {
	// A callback or another recorded submission always wins over a missing lookup.
	latest, ok := t.store.Get(task.ID)
	if !ok || latest.Video.Inbox.Status != "" || latest.UpstreamTaskID != "" {
		return
	}
	v := latest.Video
	v.Queries = task.Video.Queries
	v.LastQuery = t.now()
	v.Retried = true
	v.RetryAt = nil
	latest.Response, latest.ResponseData, latest.ResponseSummary = nil, nil, nil
	t.submit(latest, schema)
}

func (t *Tracker) videoResultSource(task *Task) {
	v := task.Video
	if v.Inbox.terminal() {
		v.Source = "callback"
		return
	}
	v.Source = "poll"
	if v.Subscribed {
		if err := t.hooks.update(v.Key, func(s *videoSubscription) { s.Missed = t.now() }); err != nil {
			t.logger.Printf("[mediad] cannot persist video callback health: %v", err)
		}
	}
}

// Sleeping recovery tasks do not occupy a generation slot. The existing minute
// maintenance loop runs the final lookup, including after a restart.
func (t *Tracker) dueVideoRecovery(now time.Time) []string {
	t.store.mu.RLock()
	defer t.store.mu.RUnlock()
	videoWindow := t.store.videoWindow()
	var ids []string
	for id, x := range t.store.tasks {
		v := x.Video
		if x.Status != StatusRecoveryRequired || !x.videoWindowEnabled() || x.videoChecked(videoWindow) {
			continue
		}
		due := !v.Dormant && !now.Before(t.videoDue(x, 0, time.Time{}))
		if !now.Before(x.CreatedAt.Add(videoWindow)) || v.pending() || due || v.Dormant && v.Inbox.terminal() && !now.Before(v.LastQuery.Add(5*time.Minute)) {
			ids = append(ids, id)
		}
	}
	return ids
}
