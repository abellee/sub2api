package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"sync/atomic"
	"time"
)

const resultStagingTimeout = 10 * time.Minute

func (t *Tracker) taskSchema(task *Task) (*Schema, bool) {
	if task.Schema != nil {
		return task.Schema, true
	}
	if t.schemas == nil {
		return nil, false
	}
	return t.schemas(task.SchemaID)
}

// Drop the URL (it may contain provider credentials), retain the transport failure.
func upstreamCause(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return err.Error()
}

func (t *Tracker) recovery(task *Task, reason string) {
	task.Status = StatusRecoveryRequired
	if task.RecoveryAt == nil {
		now := t.now()
		task.RecoveryAt = &now
	}
	task.ErrorMessage = reason
	if err := t.store.Update(task); err != nil {
		t.logger.Printf("[mediad] persist recovery status %s: %v", task.ID, err)
	}
}

// 上游结果已返回时，短暂写盘失败仍留在工作协程重试，避免仅记录日志后丢掉响应。
func (t *Tracker) saveResult(task *Task) bool {
	logged := false
	for {
		if err := t.store.Update(task); err == nil {
			return true
		} else if errors.Is(err, errTaskExpired) {
			return false
		} else if !logged {
			t.logger.Printf("[mediad] waiting for result storage %s: %v", task.ID, err)
			logged = true
		}
		select {
		case <-t.ctx.Done():
			return false
		case <-time.After(time.Second):
		}
	}
}

func (t *Tracker) run(id string) {
	task, ok := t.store.Get(id)
	if !ok {
		return
	}
	if task.Status == StatusFailed || task.Status == StatusSucceeded {
		if task.CallbackState == CallbackExhausted && task.hasRemoteVideo() {
			t.archiveVideos(task)
			return
		}
		if task.CallbackState != CallbackConfirmed {
			t.deliver(task)
		}
		return
	}
	schema, ok := t.taskSchema(task)
	if !ok {
		t.recovery(task, "schema_missing")
		return
	}
	switch task.Status {
	case StatusQueued:
		t.submit(task, schema)
	case StatusSubmitting:
		if len(task.Response) > 0 || task.ResponseData != nil {
			t.consumeResponse(task, schema)
			break
		}
		if task.QueryByTaskID {
			t.lostReceipt(task, "upstream response lost")
		} else if schema.Request.IdempotencyHeader != "" {
			t.submit(task, schema)
		} else {
			t.recovery(task, "upstream response lost; attach upstream task ID or response; unsafe to submit again")
		}
	case StatusProcessing:
		// Poll below, after any submission buffers have been released.
	case StatusDownloading:
		t.finishFiles(task)
	case StatusSucceeded, StatusFailed:
		if task.CallbackState != CallbackConfirmed {
			t.deliver(task)
		}
	}
	if saved, ok := t.store.Get(id); ok && (saved.Status == StatusProcessing || saved.Status == StatusRecoveryRequired) {
		t.trackLoop(id)
	}
}

func (t *Tracker) submit(task *Task, schema *Schema) {
	if task.Request == nil {
		t.recovery(task, "missing saved upstream request")
		return
	}
	task.CreateErrorArchive, task.ErrorArchive, task.PrivateCause, task.ResponseStatus = "-", "-", "", 0
	task.Status = StatusSubmitting
	if err := t.store.Update(task); err != nil {
		t.logger.Printf("[mediad] persist before submit %s: %v", task.ID, err)
		return
	}
	timeout := time.Duration(schema.Upstream.Create.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = t.creationTimeout()
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.ctx, timeout)
	defer cancel()
	bodyReader, bodySize, err := t.store.requestReader(task)
	if err != nil {
		t.recovery(task, "saved request body unavailable")
		return
	}
	defer bodyReader.Close()
	r, err := http.NewRequestWithContext(ctx, task.Request.Method, task.Request.URL, bodyReader)
	if err != nil {
		task.PrivateCause = "invalid saved upstream request: " + upstreamCause(err)
		t.recovery(task, "invalid saved request")
		return
	}
	r.ContentLength = bodySize
	r.Header = task.Request.Header.Clone()
	if name := schema.Request.IdempotencyHeader; name != "" {
		r.Header.Set(name, task.ID)
	}
	// A DNS failure after a redirect does not rule out acceptance of the first POST.
	var connected atomic.Bool
	if task.QueryByTaskID {
		r = r.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
		}))
	}
	resp, err := t.client.Do(r)
	if err != nil {
		// 不把断线当成生成失败：上游可能已接受并产生费用。
		if t.ctx.Err() == nil {
			task.PrivateCause = "submitting upstream request: " + upstreamCause(err)
			var dns *net.DNSError
			if task.Video == nil && task.QueryByTaskID && !connected.Load() && errors.As(err, &dns) {
				task.ErrorCode = "upstream_dns_failed"
				t.complete(task, StatusFailed, nil, nil, "Upstream DNS lookup failed before submission.")
				return
			}
			t.lostReceipt(task, "upstream response unavailable; verify upstream before retry")
		}
		return
	}
	defer resp.Body.Close()
	body, release, err := t.bufferedResponse(t.ctx, task, "create", resp, 64<<20)
	defer release()
	if err != nil || len(body) > 64<<20 {
		if t.ctx.Err() == nil {
			if err != nil {
				task.PrivateCause = "reading upstream response: " + upstreamCause(err)
			}
			t.lostReceipt(task, "upstream response incomplete; verify upstream before retry")
		}
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if task.QueryByTaskID {
			task.ResponseStatus = resp.StatusCode
			if resp.StatusCode == http.StatusConflict {
				task.Response = body
				// Fetch the original once for comparison. Never settle conflicting input.
				task.ErrorCode = "lookup_conflict"
				t.lostReceipt(task, "conflicting upstream task")
				return
			}
			state := lookupState(task, schema, body, resp.StatusCode, "create")
			if t.handleLookupState(task, schema, body, state) {
				return
			}
			if state == errSubmitting || state == errSubmissionUnknown {
				t.lostReceipt(task, "submission pending")
				return
			}
			if task.Video != nil && resp.StatusCode == http.StatusServiceUnavailable && resp.Header.Get("X-Video-Submission") == "not-started" && lookupProviderID(schema, body) == "" && !task.Video.Retried {
				at := videoRetryAfter(t.now(), resp.Header.Get("Retry-After"))
				task.Video.RetryAt = &at
			}
			if task.Video == nil && resp.StatusCode == http.StatusServiceUnavailable && lookupErrorCode(body) == "system_cpu_overloaded" && lookupProviderID(schema, body) == "" {
				task.Response = body
				t.complete(task, StatusFailed, nil, nil, "Upstream rejected the request due to overload.")
				return
			}
		} else if task.Request.Creative != nil {
			if mode := creativeRejection(schema, resp.StatusCode, body); mode != "" {
				if err := t.prepareCreativeRetry(ctx, task, mode); err == nil {
					// The saved retry has no fallback marker. Reuse this task and
					// provider idempotency key, including across worker restarts.
					release()
					t.submit(task, schema)
					return
				} else {
					task.PrivateCause = "creative fallback: " + upstreamCause(err)
				}
			}
		}
		task.ResponseStatus = resp.StatusCode
		task.Response = body
		// A model routing refusal never started generation. Other server errors
		// can arrive after acceptance, so keep the original verification path.
		if resp.StatusCode == http.StatusRequestTimeout || (resp.StatusCode >= 500 && !modelRejected(schema, body)) {
			t.lostReceipt(task, fmt.Sprintf("upstream HTTP %d; acceptance unknown", resp.StatusCode))
		} else {
			// Retain the reason for callback retries after response cleanup.
			if task.CreativeOperation != "" {
				if reason := creativeFailureText(schema.Response.ErrorMessage, body); reason != "" {
					if task.PrivateCause != "" {
						reason += " (" + task.PrivateCause + ")"
					}
					task.PrivateCause = reason
				}
			}
			t.complete(task, StatusFailed, nil, nil, fmt.Sprintf("upstream HTTP %d", resp.StatusCode))
		}
		return
	}
	// bufferedResponse persisted the original before parsing. Use the bytes
	// already covered by its reservation instead of writing and decoding again.
	task.Response = body
	t.processResponse(task, schema, release)
}

func modelRejected(schema *Schema, body []byte) bool {
	var fields map[string]any
	if len(body) > 64<<10 || json.Unmarshal(body, &fields) != nil {
		return false
	}
	code, ok := ResolvePath(fields, "error.code")
	if !ok {
		code = fields["code"]
	}
	if status, _ := fields["status"].(string); status != "" && status != "failed" && status != "error" && status != "rejected" {
		return false
	}
	return code == "model_not_found" && fields["submission_status"] == nil && !hasSubmissionEvidence(schema, fields)
}

func hasSubmissionEvidence(schema *Schema, fields map[string]any) bool {
	for _, path := range []string{schema.Response.TaskID, "id", "task_id", "request_id", "data.id", "data.task_id", "data.request_id"} {
		if path == "" {
			continue
		}
		if value, ok := ResolvePath(fields, path); ok && value != nil && value != "" {
			return true
		}
	}
	return false
}

func (t *Tracker) consumeResponse(task *Task, schema *Schema) {
	release, err := reserveSavedResults(t.ctx, task, true)
	if err != nil {
		return
	}
	defer release()
	if err := t.loadSavedResults(t.ctx, task, true, false); err != nil {
		t.lostReceipt(task, "saved response unavailable")
		return
	}
	t.processResponse(task, schema, release)
}

func (t *Tracker) processResponse(task *Task, schema *Schema, release func()) {
	body := task.Response
	interaction := schema.Upstream.Create.Path == "/v1beta/interactions"
	if interaction && !json.Valid(body) {
		response, err := collectInteractionSSE(body)
		if err != nil {
			t.recovery(task, "interaction stream incomplete; saved response needs verification")
			return
		}
		body = response
		task.Response = response
	}
	// Interactions may have been converted from SSE to JSON. Persist the
	// converted form via offload, just like a new response.
	if task.ResponseData != nil && !interaction {
		if len(task.ResponseSummary) == 0 {
			task.ResponseSummary = compactResponse(body)
		}
		task.Response = nil
	}
	if schema.Mode == "sync" {
		quantity, unit, err := extractTaskUsage(schema, task, body)
		if err == nil && quantity == 0 && schema.Response.Usage.Quantity == "$result_files" {
			task.ResponseStatus = 200
			t.complete(task, StatusFailed, nil, nil, "upstream returned no images")
			return
		}
		var usage *Usage
		if err == nil {
			usage = &Usage{Quantity: quantity, Unit: unit}
		}
		task.Result = ExtractResult(schema, body)
		if !t.saveResult(task) {
			return
		}
		release()
		t.complete(task, StatusSucceeded, usage, nil, "")
		return
	}
	var id string
	if task.QueryByTaskID {
		state := lookupState(task, schema, body, task.ResponseStatus, "create")
		if t.handleLookupState(task, schema, body, state) {
			return
		}
		if state == errSubmitting || state == errSubmissionUnknown {
			t.lostReceipt(task, "submission pending")
			return
		}
		id = lookupProviderID(schema, body)
		if id == task.ID {
			id = ""
		}
	} else {
		id, _ = ExtractTaskID(schema, body)
	}
	if id == "" {
		t.lostReceipt(task, "cannot extract upstream task ID; saved response needs recovery")
		return
	}
	task.acceptProviderID(id)
	if task.Video != nil {
		task.Video.Unknown = false
	}
	task.Status = StatusProcessing
	task.PollStartedAt = time.Now()
	if !t.saveResult(task) {
		return
	}
}

func (t *Tracker) finishFiles(task *Task) {
	if t.stager == nil {
		return
	}
	// CompletedAt records the upstream result time, so restart cannot reset this limit.
	if task.CompletedAt == nil {
		now := t.now()
		task.CompletedAt = &now
		if !t.saveResult(task) {
			return
		}
	}
	ctx, cancel := context.WithDeadline(t.ctx, task.CompletedAt.Add(resultStagingTimeout))
	defer cancel()
	for attempt := 0; ; attempt++ {
		attempts := t.stagingAttempts()
		if attempts <= 0 {
			attempts = 3
		}
		if attempt >= attempts {
			break
		}
		if ctx.Err() != nil {
			break
		}
		task.ErrorArchive = "-"
		if task.ResponseData != nil {
			task.Response = nil
		}
		files, err := t.stageSavedResult(ctx, task)
		if err != nil {
			task.PrivateCause = "retrieving result files: " + upstreamCause(err)
		}
		if t.ctx.Err() != nil {
			return
		}
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			task.Files = files
			task.Status = StatusSucceeded
			task.ErrorMessage = ""
			if !t.saveResult(task) {
				return
			}
			t.deliver(task)
			return
		}
		task.ErrorMessage = "result staging: " + err.Error()
		if err := t.store.Update(task); err != nil {
			return
		}
		// 可查询的上游重新读取结果，刷新可能过期的下载地址。
		if schema, ok := t.taskSchema(task); ok && task.UpstreamTaskID != "" && attempt+1 < attempts {
			archive := task.ErrorArchive
			status, body, release, qerr := t.pollOnceContext(ctx, task, schema)
			task.ErrorArchive = archive
			if qerr == nil && schema.IsTerminalSuccess(status) {
				task.Result = ExtractResult(schema, body)
				if err := t.store.Update(task); err != nil {
					release()
					return
				}
			}
			body = nil
			release()
		}
		if attempt+1 == attempts {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	if t.ctx.Err() != nil {
		return
	}
	task.ErrorCode = "result_staging_failed"
	message := "Media result could not be retrieved after retries. Stop polling and contact support with the task ID."
	if ctx.Err() != nil {
		task.ErrorCode = "result_staging_timeout"
		message = "Media result retrieval exceeded 10 minutes. Stop polling and contact support with the task ID."
	}
	t.complete(task, StatusFailed, nil, nil, message)
}

func (t *Tracker) loadSavedResults(ctx context.Context, task *Task, response, result bool) error {
	logged := false
	for {
		err := t.store.loadPayloadFields(task, response, result)
		if err == nil {
			return nil
		}
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) {
			return err
		}
		if !logged {
			t.logger.Printf("[mediad] waiting for saved payload task=%s: %v", task.ID, err)
			logged = true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (t *Tracker) stageSavedResult(ctx context.Context, task *Task) ([]ResultFile, error) {
	release, err := reserveSavedResults(ctx, task, false)
	if err != nil {
		return nil, err
	}
	defer release()
	if task.ResultData != nil {
		defer func() { task.Result = nil }()
	}
	if err := t.loadSavedResults(ctx, task, false, true); err != nil {
		return nil, err
	}
	return t.resultStager().Stage(ctx, task)
}
