package relay

import (
	"encoding/json"
	"errors"
	"net/http"
)

// The submitted request and lookup capability are saved together. Never infer
// support from today's settings when resuming historical tasks.
func (task *Task) queryID() string {
	if task.Video != nil && task.UpstreamTaskID != "" {
		return task.UpstreamTaskID
	}
	if task.QueryByTaskID {
		return task.ID
	}
	return task.UpstreamTaskID
}

func (task *Task) autoQuery() bool {
	return task.queryID() != "" && task.ErrorCode != "lookup_review"
}

// A lost receipt is still a running job. Start normal polling even when
// periodic checks of overdue tasks are disabled. Keep the request until found.
func (t *Tracker) lostReceipt(task *Task, reason string) {
	if !task.QueryByTaskID {
		t.recovery(task, reason)
		return
	}
	if task.Video != nil {
		task.Video.Unknown = true
	}
	task.Status = StatusProcessing
	task.PollStartedAt = t.now()
	t.saveResult(task)
}

func (t *Tracker) reviewLookup(task *Task, reason string) {
	task.ErrorCode = "lookup_review"
	t.recovery(task, reason)
}

var errReviewLookup = errors.New("upstream submission needs verification")
var errSubmissionFailed = errors.New("upstream submission failed")
var errLookupMissing = errors.New("task_not_exist")
var errSubmissionUnknown = errors.New("submit_unknown")
var errSubmitting = errors.New("upstream still submitting")

// These states describe submission, separate from the normal rendering status.
func lookupState(task *Task, schema *Schema, body []byte, code int, phase string) error {
	if code == http.StatusGone || code == http.StatusConflict {
		return errReviewLookup
	}
	var result struct {
		ClientID   string `json:"client_task_id"`
		Submission string `json:"submission_status"`
		Status     string `json:"status"`
	}
	_ = json.Unmarshal(body, &result)
	if result.ClientID != "" && result.ClientID != task.ID {
		return errReviewLookup
	}
	if phase == "query" {
		switch code {
		case http.StatusNotFound:
			if task.Video != nil && lookupErrorCode(body) != "task_not_exist" {
				return errReviewLookup
			}
			return errLookupMissing
		case http.StatusBadRequest:
			if lookupErrorCode(body) == "task_not_exist" {
				return errLookupMissing
			}
			return errReviewLookup
		}
		if task.UpstreamTaskID != "" && code >= 200 && code < 300 {
			if id := lookupProviderID(schema, body); id != "" && id != task.ID && id != task.UpstreamTaskID {
				return errReviewLookup
			}
		}
	}
	switch result.Submission {
	case "submit_unknown":
		// A provider record exists, but actual generation is still unconfirmed.
		if task.ErrorCode != "lookup_conflict" && task.UpstreamTaskID == "" && (phase == "create" || result.ClientID == task.ID) {
			if id := lookupProviderID(schema, body); id != "" && id != task.ID {
				task.acceptProviderID(id)
			}
		}
		return errSubmissionUnknown
	case "submitting":
		return errSubmitting
	case "submit_failed":
		return errSubmissionFailed
	}
	if result.Status == "failed" && code >= 200 && code < 300 {
		return errSubmissionFailed
	}
	return nil
}

func lookupErrorCode(body []byte) string {
	var response struct {
		Code  string
		Error struct{ Code string }
	}
	_ = json.Unmarshal(body, &response)
	return firstNonEmpty(response.Code, response.Error.Code)
}

// Some providers use id on create but only task_id on subsequent queries.
func lookupProviderID(schema *Schema, body []byte) string {
	if id, err := ExtractTaskID(schema, body); err == nil {
		return id
	}
	var aliases struct {
		ID     string `json:"id"`
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(body, &aliases)
	return firstNonEmpty(aliases.ID, aliases.TaskID)
}

func (task *Task) acceptProviderID(id string) {
	task.UpstreamTaskID = id
	task.Request, task.RequestData = nil, nil
}

func (t *Tracker) handleLookupState(task *Task, schema *Schema, body []byte, err error) bool {
	switch err {
	case errReviewLookup:
		task.Response = body
		t.reviewLookup(task, "upstream submission uncertain or unavailable; verify original task")
	case errSubmissionFailed:
		if task.UpstreamTaskID == "" {
			if id := lookupProviderID(schema, body); id != "" && id != task.ID {
				task.acceptProviderID(id)
			}
		}
		task.PrivateCause = ""
		task.Response = body
		t.complete(task, StatusFailed, nil, nil, firstNonEmpty(ExtractErrorMessage(schema, body), "upstream submission failed"))
	default:
		return false
	}
	return true
}
