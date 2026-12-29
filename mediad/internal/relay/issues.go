package relay

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type manualSettlement struct {
	AdminID int64     `json:"admin_id"`
	At      time.Time `json:"at"`
	Seconds int       `json:"seconds,omitempty"`
}

// Keep raw upstream responses and callback URLs out of the admin list.
type taskIssue struct {
	UpstreamErrors []videoError `json:"upstream_errors,omitempty"`

	Videos       []videoArchive `json:"videos,omitempty"`
	ArchiveError string         `json:"archive_error,omitempty"`
	ID           string         `json:"task_id"`
	UpstreamID   string         `json:"upstream_task_id"`
	UserID       string         `json:"user_id"`
	GroupID      string         `json:"group_id"`
	Model        string         `json:"model"`
	CreatedAt    time.Time      `json:"created_at"`
	Kind         string         `json:"kind"`
	Reason       string         `json:"reason"`
	HTTPStatus   int            `json:"http_status,omitempty"`
	Attempts     int            `json:"attempts"`
	NeedsSeconds bool           `json:"needs_seconds"`
	Seconds      float64        `json:"seconds,omitempty"`
	Busy         bool           `json:"busy"`
}

func canRecheck(t *Task) bool {
	return t.Status == StatusFailed || t.Status == StatusRecoveryRequired || t.Status == StatusInterrupted
}

// Use the same scope for the list and manual settlement. Failed creations
// can have neither a result file nor a reported duration.
func (tr *Tracker) videoIssueKind(t *Task) string {
	kind := issueKind(t)
	if kind == "" || !tr.isVideoTask(t) {
		return ""
	}
	return kind
}

func (tr *Tracker) isVideoTask(t *Task) bool {
	if t.Schema != nil {
		return usageUnit(t.Schema) == UnitSecond
	}
	// Recovery expiry clears the schema snapshot but keeps the original route.
	switch t.InboundEndpoint {
	case "/v1/videos", "/v1/videos/generations", "/videos", "/videos/generations":
		return true
	}
	if t.Usage != nil {
		return t.Usage.Unit == UnitSecond
	}
	if len(t.VideoArchives) > 0 {
		return true
	}
	for _, file := range t.Files {
		if strings.HasPrefix(file.ContentType, "video/") {
			return true
		}
	}
	schema, ok := tr.taskSchema(t)
	return ok && (t.SchemaVersion == 0 || t.SchemaVersion == schema.Version) && usageUnit(schema) == UnitSecond
}

func issueKind(t *Task) string {
	switch {
	case t.Status == StatusSucceeded && t.CallbackState != CallbackConfirmed && (t.CallbackAttempts > 0 || t.CallbackState == CallbackDisabled || t.CallbackState == CallbackExhausted || t.Usage == nil || t.ManualSettlement != nil):
		return "settlement"
	case t.Status == StatusDownloading && t.ManualSettlement != nil:
		return "settlement"
	case t.stagingFailed():
		if t.ErrorCode == "result_staging_timeout" {
			return "timeout"
		}
		return "retrieval"
	case t.ErrorCode == "recovery_expired" || strings.HasPrefix(t.ErrorMessage, "poll_timeout"):
		return "timeout"
	case t.Status == StatusRecoveryRequired || t.Status == StatusInterrupted:
		return "unknown"
	case t.Status == StatusFailed:
		return "failed"
	}
	return ""
}

func (h *ManagementHandler) issue(t *Task) taskIssue {
	v := taskIssue{ID: t.ID, UpstreamID: t.UpstreamTaskID, UserID: t.UserID, GroupID: t.GroupID, Model: t.Model, CreatedAt: t.CreatedAt, Kind: issueKind(t), Attempts: t.CallbackAttempts}
	schema, ok := h.tracker.taskSchema(t)
	v.UpstreamErrors = h.store.videoErrors(t)
	v.ArchiveError = t.ArchiveError
	if len(t.Files) == 0 {
		for _, a := range t.VideoArchives {
			v.Videos = append(v.Videos, a)
		}
	}
	for _, f := range t.Files {
		if !t.remoteVideo(f) {
			continue
		}
		a := t.VideoArchives[f.ID]
		if a.Source == "" && h.tracker.stager != nil {
			if mapping, err := h.tracker.remoteMapping(t.ID, f.ID); err == nil {
				a.Source = mapping.URL
			}
		}
		v.Videos = append(v.Videos, a)
	}
	if t.Usage != nil && t.Usage.Unit == UnitSecond && t.Usage.Quantity > 0 {
		v.Seconds = t.Usage.Quantity
	}
	// Failed and timed-out jobs must be verified first. Only ask for seconds after success.
	v.NeedsSeconds = ok && usageUnit(schema) == UnitSecond && v.Seconds == 0 && t.Status == StatusSucceeded
	switch {
	case t.Status == StatusDownloading:
		v.Reason = "retrieving"
	case t.Status == StatusSucceeded:
		switch {
		case v.NeedsSeconds:
			v.Reason = "duration"
			if s, ok := t.Parameters["duration"].(string); ok && videoSeconds(s) == 0 {
				v.Reason = "textDuration"
			}
		case t.Usage == nil || t.Usage.Quantity <= 0:
			v.Reason = "usage"
		case t.CallbackState == CallbackDisabled:
			v.Reason = "disabled"
		default:
			v.Reason = "callback"
			fmt.Sscanf(t.LastCallbackError, "callback status %d", &v.HTTPStatus)
			if strings.HasPrefix(t.LastCallbackError, "settlement:") {
				v.Reason = strings.TrimPrefix(t.LastCallbackError, "settlement:")
			}
		}
	case t.Video != nil && t.Video.Inbox.Late && t.Status == StatusFailed:
		v.Reason = "lateSuccess"
	case t.ErrorCode == "upstream_dns_failed":
		v.Reason = "dns"
	case t.stagingFailed():
		v.Reason = "file"
		if t.ErrorCode == "result_staging_timeout" {
			v.Reason = "fileTimeout"
		}
	case v.Kind == "timeout" && t.UpstreamTaskID != "":
		v.Reason = "poll"
	case v.Kind == "timeout" || v.Kind == "unknown":
		v.Reason = "unverified"
		cause := t.PrivateCause
		if t.ResponseStatus >= 400 {
			v.HTTPStatus = t.ResponseStatus
		}
		if t.ErrorCode == "recovery_expired" && h.store.root != "" && safeID(t.ID) {
			var prev struct {
				Cause string `json:"private_cause"`
			}
			if b, err := os.ReadFile(filepath.Join(h.store.root, "expired-tasks", t.ID+".json")); err == nil && json.Unmarshal(b, &prev) == nil {
				cause = prev.Cause
			}
		}
		switch {
		case strings.Contains(cause, "x509:"):
			v.Reason = "certificate"
		case strings.Contains(cause, "lookup "):
			v.Reason = "dns"
		case t.Status == StatusInterrupted:
			v.Reason = "interrupted"
		case strings.HasPrefix(t.ErrorMessage, "schema_missing"):
			v.Reason = "schema"
		}
	default:
		v.Reason = "rejected"
		if t.ResponseStatus >= 400 {
			v.HTTPStatus = t.ResponseStatus
		}
		// Keep the local classification independent of the provider message.
		msg := strings.ToLower(t.ErrorMessage + " " + t.PrivateCause + " " + string(t.ResponseSummary))
		switch {
		case strings.Contains(msg, "moderation"), strings.Contains(msg, "content_policy"), strings.Contains(msg, "违规"):
			v.Reason = "policy"
		case t.ResponseStatus == 429:
			v.Reason = "limited"
		case t.ResponseStatus == 401 || t.ResponseStatus == 403:
			v.Reason = "auth"
		case t.ResponseStatus == 400 || t.ResponseStatus == 422:
			v.Reason = "invalid"
		case strings.Contains(msg, "no video"), strings.Contains(msg, "no result files"):
			v.Reason = "noOutput"
		}
	}
	return v
}

// Keep the view independent of task state, including recovery and billing.
// A task still running at reset may become an issue later.
type issueView struct {
	ResetAt time.Time       `json:"reset_at"`
	Hidden  map[string]bool `json:"hidden"`
}

func (h *ManagementHandler) issueViewPath() string {
	return filepath.Join(h.store.root, "views", "video-issues.json")
}

func (h *ManagementHandler) readIssueView() (v issueView, err error) {
	if h.store.root == "" {
		return v, nil
	}
	b, err := os.ReadFile(h.issueViewPath())
	if os.IsNotExist(err) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(b, &v)
	return v, err
}

func (h *ManagementHandler) handleResetIssues(w http.ResponseWriter, r *http.Request) {
	if h.store.root == "" {
		writeError(w, 503, "storage_required", "persistent task storage required")
		return
	}
	h.issueResetMu.Lock()
	defer h.issueResetMu.Unlock()
	previous, err := h.readIssueView()
	if err != nil {
		writeError(w, 500, "issue_view_read", "cannot read video issue view")
		return
	}
	h.store.mu.RLock()
	v := issueView{ResetAt: h.now().UTC(), Hidden: make(map[string]bool)}
	added := 0
	for id, task := range h.store.tasks {
		if previous.Hidden[id] {
			v.Hidden[id] = true
		} else if h.tracker.videoIssueKind(task) != "" {
			v.Hidden[id] = true
			added++
		}
	}
	h.store.mu.RUnlock()
	if err := WriteState(h.issueViewPath(), v); err != nil {
		writeError(w, 500, "issue_view_write", "cannot save video issue view")
		return
	}
	writeJSON(w, 200, map[string]any{"reset_at": v.ResetAt, "newly_hidden": added, "hidden": len(v.Hidden)})
}

func (h *ManagementHandler) handleIssues(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	view, err := h.readIssueView()
	if err != nil {
		writeError(w, 500, "issue_view_read", "cannot read video issue view")
		return
	}
	q := r.URL.Query()
	filter := q.Get("kind")
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	_, numericErr := strconv.ParseUint(search, 10, 64)
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size < 1 || size > 100 {
		size = 25
	}
	// Store entries are replaced on update. Keep references only to matching tasks and
	// sort outside the lock instead of cloning all requests and credentials on every page.
	var matches []*Task
	counts := map[string]int{}
	h.store.mu.RLock()
	for _, t := range h.store.tasks {
		if view.Hidden[t.ID] {
			continue
		}
		kind := h.tracker.videoIssueKind(t)
		if kind == "" {
			continue
		}
		if search != "" {
			if numericErr == nil {
				if search != t.UserID && search != t.GroupID && search != t.UpstreamTaskID {
					continue
				}
			} else if !strings.Contains(strings.ToLower(t.ID+" "+t.UpstreamTaskID+" "+t.Model), search) {
				continue
			}
		}
		counts[kind]++
		if filter == "" || filter == kind {
			matches = append(matches, t)
		}
	}
	h.store.mu.RUnlock()
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].CreatedAt.Equal(matches[j].CreatedAt) {
			return matches[i].ID < matches[j].ID
		}
		return matches[i].CreatedAt.After(matches[j].CreatedAt)
	})
	page = max(1, min(page, (len(matches)+size-1)/size))
	start := (page - 1) * size
	issues := make([]taskIssue, 0, size)
	for _, t := range matches[start:min(start+size, len(matches))] {
		issues = append(issues, h.issue(t))
	}
	h.tracker.activeMu.Lock()
	for i := range issues {
		issues[i].Busy = h.tracker.active[issues[i].ID]
	}
	h.tracker.activeMu.Unlock()
	writeJSON(w, 200, map[string]any{"tasks": issues, "total": len(matches), "counts": counts, "page": page, "page_size": size})
}
