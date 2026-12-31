package relay

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type settleInput struct {
	Seconds *int  `json:"seconds,omitempty"`
	AdminID int64 `json:"admin_id"`
	// Supplied by the main site only when an expired task no longer has its connection.
	Base       string `json:"base,omitempty"`
	Credential string `json:"credential,omitempty"`
}

// Claim just this ID during verification. Never hold the tracker lock over network I/O.
func (h *ManagementHandler) handleSettleIssue(w http.ResponseWriter, r *http.Request) {
	var in settleInput
	if err := decodeJSONBody(w, r, &in, 64<<10); err != nil || in.Seconds != nil && (*in.Seconds < 1 || *in.Seconds > math.MaxInt32) {
		writeError(w, 400, "bad_request", "invalid billing seconds")
		return
	}
	id := r.PathValue("taskID")
	tr := h.tracker
	result := func(code string) { writeJSON(w, 200, map[string]string{"outcome": code}) }
	tr.activeMu.Lock()
	if tr.active[id] || tr.ctx.Err() != nil {
		tr.activeMu.Unlock()
		result("busy")
		return
	}
	tr.active[id] = true
	tr.wg.Add(1)
	tr.activeMu.Unlock()
	start := false
	defer func() {
		tr.activeMu.Lock()
		delete(tr.active, id)
		if start {
			tr.trackLocked(id)
		}
		tr.activeMu.Unlock()
		tr.wg.Done()
	}()
	task, ok := h.store.Get(id)
	if !ok || tr.videoIssueKind(task) == "" {
		result("resolved")
		return
	}
	reopen := canRecheck(task)
	if !reopen && task.Status != StatusSucceeded {
		result("busy")
		return
	}
	byClientOnly := task.QueryByTaskID && task.UpstreamTaskID == "" &&
		(task.Status == StatusRecoveryRequired || task.Status == StatusInterrupted || task.ErrorCode == "recovery_expired")
	if reopen && !byClientOnly && task.UpstreamTaskID == "" && !task.stagingFailed() {
		result("noTask")
		return
	}
	if cb := tr.CallbackSnapshot(); !cb.Enabled || cb.URL == "" {
		result("disabled")
		return
	}
	schema, ok := tr.taskSchema(task)
	if !ok || task.Schema == nil && task.SchemaVersion != 0 && task.SchemaVersion != schema.Version {
		result("schema")
		return
	}
	task.Schema = schema
	if in.Seconds != nil && (usageUnit(schema) != UnitSecond || task.Usage != nil && task.Usage.Quantity > 0) {
		result("unexpectedSeconds")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(tr.ctx, cancel)
	defer stop()
	if tr.stager == nil {
		result("file")
		return
	}
	if reopen {
		if byClientOnly || task.UpstreamTaskID != "" {
			q := schema.Upstream.Query
			if q == nil || !strings.EqualFold(firstNonEmpty(q.Method, "GET"), "GET") || !strings.Contains(q.Path, "{task_id}") {
				result("schema")
				return
			}
			restored := task.Credential == "" || task.UpstreamURL == ""
			if restored {
				if in.Base == "" || in.Credential == "" {
					writeJSON(w, 200, map[string]any{"outcome": "connection", "account_id": task.AccountID})
					return
				}
				task.UpstreamURL, task.Credential = in.Base, in.Credential
			}
			status, body, release, err := tr.pollOnceContext(ctx, task, schema)
			defer release()
			switch err {
			case errSubmissionUnknown, errSubmitting, errLookupMissing:
				result("pending")
				return
			case errSubmissionFailed:
				result("rejected")
				return
			}
			if err != nil {
				result("query")
				return
			}
			switch ClassifyStatus(schema, status) {
			case "failed":
				result("rejected")
				return
			case "succeeded":
			default:
				result("pending")
				return
			}
			// A late result must match the saved identifier before billing.
			if byClientOnly {
				var echo struct {
					ClientID string `json:"client_task_id"`
				}
				if json.Unmarshal(body, &echo) != nil || echo.ClientID != task.ID {
					result("mismatch")
					return
				}
				if id := lookupProviderID(schema, body); id != "" && id != task.ID {
					task.acceptProviderID(id)
				}
			} else if returned, err := ExtractTaskID(schema, body); (restored || err == nil) && returned != task.UpstreamTaskID {
				result("mismatch")
				return
			}
			task.Response, task.ResponseStatus, task.Result = body, 200, ExtractResult(schema, body)
			task.ResponseData, task.ResponseSummary, task.ResultData = nil, nil, nil
		} else {
			// A synchronous provider may have succeeded but file staging failed.
			if task.ResponseData == nil && len(task.Response) == 0 {
				result("noTask")
				return
			}
			release, err := h.store.errorResponse(task)
			if err != nil {
				result("file")
				return
			}
			defer release()
			task.Result = ExtractResult(schema, task.Response)
			if len(task.Result) == 0 && usageUnit(schema) != UnitSecond {
				result("file")
				return
			}
		}
		// A requested output duration can omit billable reference footage.
		if n, unit, err := ExtractUsage(schema, task.Response); err == nil && n > 0 {
			if in.Seconds != nil {
				result("unexpectedSeconds")
				return
			}
			task.Usage = &Usage{Quantity: n, Unit: unit}
		}
	}
	if in.Seconds != nil {
		task.Usage = &Usage{Unit: UnitSecond, Quantity: float64(*in.Seconds)}
	}
	missingSeconds := false
	if task.Usage == nil || task.Usage.Quantity <= 0 {
		if usageUnit(schema) == UnitSecond {
			if !reopen {
				result("duration")
				return
			}
			// A late result must be saved now, even if the operator closes the dialog.
			missingSeconds = true
		} else if schema.Response.Usage.Quantity != "$result_files" {
			result("usage")
			return
		}
	}
	now := tr.now()
	if reopen {
		// Re-enter at file retrieval, never creation. Failed tasks have an empty-file acknowledgement.
		task.Status, task.CompletedAt, task.RecoveryAt = StatusDownloading, &now, nil
		task.ErrorCode, task.ErrorMessage, task.PrivateCause = "", "", ""
		task.FilesAcknowledged, task.FilesDeletedAt = false, nil
		task.Request, task.RequestData = nil, nil
	} else if !tr.filesAvailable(ctx, task) {
		result("file")
		return
	}
	manual := &manualSettlement{AdminID: in.AdminID, At: now}
	if in.Seconds != nil {
		manual.Seconds = *in.Seconds
	} else if !reopen && task.ManualSettlement != nil {
		manual.Seconds = task.ManualSettlement.Seconds
	}
	task.ManualSettlement = manual
	task.CallbackState, task.CallbackAttempts, task.LastCallbackAt, task.LastCallbackError = CallbackPending, 0, nil, ""
	if err := h.store.update(task, reopen); err != nil {
		result("changed")
		return
	}
	tr.logger.Printf("[mediad] manual settlement admin=%d task=%s seconds=%d rechecked=%t", in.AdminID, id, task.ManualSettlement.Seconds, reopen)
	start = true
	if missingSeconds {
		result("duration")
		return
	}
	result("started")
}

// A stored URL can expire while an operator investigates a billing problem.
func (tr *Tracker) filesAvailable(ctx context.Context, t *Task) bool {
	if t.FilesAcknowledged || len(t.Files) == 0 {
		return false
	}
	for _, f := range t.Files {
		// The archive worker verifies the full copy before settlement.
		if t.remoteVideo(f) {
			continue
		}
		if !f.Remote {
			info, err := os.Stat(filepath.Join(tr.stager.Root, t.ID, f.ID))
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() != f.Size {
				return false
			}
			continue
		}
		mapping, err := tr.remoteMapping(t.ID, f.ID)
		if err != nil {
			return false
		}
		resp, err := tr.resultStager().requestRemote(ctx, mapping, http.MethodGet, http.Header{"Range": {"bytes=0-511"}})
		if err != nil {
			return false
		}
		sample, err := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		if err != nil || len(sample) == 0 || (resp.StatusCode != 200 && resp.StatusCode != 206) || !isMediaResponse(resp.Header.Get("Content-Type"), sample) {
			return false
		}
	}
	return true
}

func isMediaResponse(ct string, sample []byte) bool {
	if ct == "" || strings.HasPrefix(ct, "application/octet-stream") {
		ct = http.DetectContentType(sample)
	}
	return strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "audio/")
}
