package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Private diagnostics are separate from task snapshots: callbacks, media cleanup and task GC must not erase them.
type upstreamErrorRecord struct {
	TaskID        string      `json:"task_id"`
	UserID        string      `json:"user_id"`
	GroupID       string      `json:"group_id,omitempty"`
	Model         string      `json:"model,omitempty"`
	Phase         string      `json:"phase"`
	RecordedAt    time.Time   `json:"recorded_at"`
	Method        string      `json:"method,omitempty"`
	URL           string      `json:"url,omitempty"`
	StatusCode    int         `json:"status_code"`
	Status        string      `json:"status"`
	Header        http.Header `json:"headers"`
	Trailer       http.Header `json:"trailers,omitempty"`
	ContentLength int64       `json:"content_length"`
	Protocol      string      `json:"protocol"`
	BodyFile      string      `json:"body_file"`
	BodyBytes     int64       `json:"body_bytes"`
	ReadError     string      `json:"read_error,omitempty"`
	StorageError  string      `json:"storage_error,omitempty"`
}

// Stream the complete error body to disk, including non-JSON and large responses, without keeping it in memory.
func (s *MemoryStore) recordUpstreamError(task *Task, phase string, resp *http.Response, body io.Reader, initialReadErr error) (string, error) {
	if s == nil || s.root == "" {
		return "", nil // In-memory stores are used by tests; production uses NewDiskStore.
	}
	if task.ID == "" || task.ID == "." || task.ID == ".." || filepath.Base(task.ID) != task.ID {
		return "", fmt.Errorf("invalid task id")
	}
	dir := filepath.Join(s.root, "upstream-errors", task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "response-*.body")
	if err != nil {
		return "", err
	}
	name := f.Name()
	record := upstreamErrorRecord{TaskID: task.ID, UserID: task.UserID, GroupID: task.GroupID, Model: task.Model,
		Phase: phase, RecordedAt: time.Now().UTC(), StatusCode: resp.StatusCode, Status: resp.Status,
		Header: resp.Header.Clone(), ContentLength: resp.ContentLength, Protocol: resp.Proto, BodyFile: filepath.Base(name)}
	if resp.Request != nil {
		record.Method = resp.Request.Method
		if resp.Request.URL != nil {
			u := *resp.Request.URL
			u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
			record.URL = u.String()
		}
	}
	n, readErr := io.Copy(f, body)
	record.BodyBytes = n
	record.Trailer = resp.Trailer.Clone()
	readErr = errors.Join(initialReadErr, readErr)
	if readErr != nil {
		record.ReadError = readErr.Error()
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(syncErr, closeErr); err != nil {
		record.StorageError = err.Error()
	}
	if err := WriteState(name+".json", record); err != nil {
		return name, err
	}
	task.ErrorArchive = filepath.Base(name)
	if phase == "create" {
		task.CreateErrorArchive = task.ErrorArchive
	}
	for _, err := range []error{readErr, syncErr, closeErr} {
		if err != nil {
			return name, err
		}
	}
	return name, nil
}

func (t *Tracker) readUpstreamResponse(task *Task, phase string, resp *http.Response, limit int64) ([]byte, error) {
	body := io.Reader(resp.Body)
	httpError := resp.StatusCode < 200 || resp.StatusCode >= 300
	if httpError {
		path, err := t.store.recordUpstreamError(task, phase, resp, body, nil)
		if err != nil {
			t.logger.Printf("[mediad] persist upstream error %s (%s): %v", task.ID, phase, err)
			if path != "" {
				return nil, err
			}
		}
		if path != "" {
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			body = f
		}
	}
	raw, readErr := io.ReadAll(io.LimitReader(body, limit+1))
	if schema, ok := t.taskSchema(task); ok && !httpError && readErr == nil && schema.Upstream.Create.Path == "/v1beta/interactions" && strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		if response, err := collectInteractionSSE(raw); err == nil {
			raw = response
		}
	}
	tooLarge := int64(len(raw)) > limit
	archive := readErr != nil || tooLarge
	if schema, ok := t.taskSchema(task); ok && !httpError && !archive {
		archive = !json.Valid(raw) || ExtractErrorMessage(schema, raw) != ""
		var envelope struct {
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(raw, &envelope) == nil && len(envelope.Error) > 0 && string(envelope.Error) != "null" {
			archive = true
		}
		if phase == "query" {
			status, _, err := ExtractStatus(schema, raw)
			archive = archive || err != nil || ClassifyStatus(schema, status) == "failed"
		} else if schema.Mode != "sync" {
			_, err := ExtractTaskID(schema, raw)
			archive = archive || err != nil
		}
	}
	if !httpError && archive {
		// Continue writing past the parser's limit without accumulating a large response in memory.
		if _, err := t.store.recordUpstreamError(task, phase, resp, io.MultiReader(bytes.NewReader(raw), body), readErr); err != nil {
			t.logger.Printf("[mediad] persist upstream error %s (%s): %v", task.ID, phase, err)
		}
	}
	if readErr == nil && tooLarge {
		readErr = fmt.Errorf("upstream response exceeds %d bytes", limit)
	}
	return raw, readErr
}

// Only legacy snapshots lack a direct pointer. Check ownership before reading a body.
func (s *MemoryStore) errorRecord(task *Task, bodyFile, phase string) (latest upstreamErrorRecord) {
	if s.root == "" || !safeID(task.ID) || bodyFile == "-" {
		return
	}
	dir := filepath.Join(s.root, "upstream-errors", task.ID)
	var names []string
	if bodyFile == "" {
		if task.stagingFailed() || task.Status == StatusInterrupted {
			return
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
				names = append(names, e.Name())
			}
		}
	} else if safeID(bodyFile) {
		names = []string{bodyFile + ".json"}
	}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var rec upstreamErrorRecord
		if json.Unmarshal(b, &rec) != nil || rec.TaskID != task.ID || rec.UserID != task.UserID || !safeID(rec.BodyFile) || rec.BodyFile+".json" != name {
			continue
		}
		if (phase == "" || rec.Phase == phase) && rec.RecordedAt.After(latest.RecordedAt) {
			latest = rec
		}
	}
	return
}

// Called only after the signed task lookup and ownership checks. Never forward provider headers.
func (h *RelayHandler) writeErrorContext(w http.ResponseWriter, task *Task) {
	if task.Status != StatusFailed && task.Status != StatusInterrupted && task.Status != StatusRecoveryRequired {
		writeError(w, http.StatusConflict, "no_task_error", "task has no terminal error")
		return
	}
	// Use the last recorded failure (async tasks may have both create and query responses).
	latest := h.store.errorRecord(task, task.ErrorArchive, "")
	if latest.BodyFile != "" {
		if f, err := os.Open(filepath.Join(h.store.root, "upstream-errors", task.ID, latest.BodyFile)); err == nil {
			defer f.Close()
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("X-Media-Error-Status", strconv.Itoa(latest.StatusCode))
			_, _ = io.Copy(w, f)
			return
		}
	}
	// Pre-archive tasks and transport failures have only the task snapshot.
	release, err := h.store.errorResponse(task)
	if err != nil {
		writeError(w, 503, "memory_busy", err.Error())
		return
	}
	defer release()
	body := ""
	if task.ResponseStatus >= 400 || (task.Status == StatusFailed && task.ResponseStatus == 200) {
		body = string(task.Response)
	}
	writeJSON(w, 200, map[string]any{"status_code": task.ResponseStatus, "body": body, "message": firstNonEmpty(task.PrivateCause, task.ErrorMessage)})
}

// Keep a minimal lookup history after expiry deletes raw provider responses.
// Do not retain URLs, headers, free-form errors or response bodies here.
func (t *Tracker) recordLookup(task *Task, id string, code int, err error) {
	if t.store.root == "" || !safeID(task.ID) {
		return
	}
	outcome := "ok"
	switch err {
	case nil:
	case errLookupMissing:
		outcome = "task_not_exist"
	case errSubmissionUnknown:
		outcome = "submit_unknown"
	case errSubmitting:
		outcome = "submitting"
	case errSubmissionFailed:
		outcome = "failed"
	case errReviewLookup:
		outcome = "lookup_review"
	default:
		outcome = "query_error"
	}
	dir := filepath.Join(t.store.root, "lookup-errors")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.logger.Printf("[mediad] lookup log %s: %v", task.ID, e)
		return
	}
	f, e := os.OpenFile(filepath.Join(dir, task.ID+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e == nil {
		e = json.NewEncoder(f).Encode(map[string]any{
			"recorded_at": t.now().UTC(), "account_id": task.AccountID, "client_task_id": task.ID,
			"upstream_task_id": task.UpstreamTaskID, "query_id": id, "http_status": code, "outcome": outcome,
		})
		e = errors.Join(e, f.Close())
	}
	if e != nil {
		t.logger.Printf("[mediad] lookup log %s: %v", task.ID, e)
	}
}
