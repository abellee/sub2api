package relay

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Admin views only. An HTTP 200 query may still carry a provider error.
type videoError struct {
	Phase      string `json:"phase"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
}

var videoPrivateText = regexp.MustCompile(`(?i)https?://[^\s<>"']+|\b(?:bearer|basic)\s+\S+|\b(?:authorization|cookie|api[-_ ]?key|(?:access[_-]?)?token|password|secret|signature|credential|prompt)["']?\s*[:=].*|\bsk-[\w-]+|[a-z0-9_+/=-]{48,}`)

func videoErrorText(task *Task, text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	for _, secret := range []string{task.Credential, task.DownloadToken} {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	text = videoPrivateText.ReplaceAllString(text, "[redacted]")
	if utf8.RuneCountInString(text) > limit {
		return string([]rune(text)[:limit-1]) + "…"
	}
	return text
}

func parseVideoError(task *Task, phase string, status int, body []byte) *videoError {
	var data map[string]any
	var code, message string
	if json.Unmarshal(body, &data) == nil {
		field := func(paths ...string) string {
			for _, path := range paths {
				if path == "" {
					continue
				}
				v, _ := ResolvePath(data, path)
				switch x := v.(type) {
				case string:
					if strings.TrimSpace(x) != "" {
						return x
					}
				case float64:
					if x != 0 {
						return strconv.FormatFloat(x, 'f', -1, 64)
					}
				}
			}
			return ""
		}
		path := ""
		if task.Schema != nil && phase != "callback" {
			path = task.Schema.Response.ErrorMessage
		}
		code = field("error.code", "error_code", "data.error.code", "data.error_code", "code")
		message = field("error.message", "error_message", "data.error.message", "data.error_message", "fail_reason", path, "error", "message", "detail", "msg")
	} else if status >= 400 && len(body) <= 1024 && utf8.Valid(body) && !strings.ContainsAny(string(body), "<>{}[]") {
		message = string(body)
	}
	if code == "" && message == "" && status < 400 {
		return nil
	}
	return &videoError{Phase: phase, HTTPStatus: status, Code: videoErrorText(task, code, 96), Message: videoErrorText(task, message, 512)}
}

func (s *MemoryStore) videoErrors(task *Task) []videoError {
	if task.Status == StatusSucceeded || task.Status == StatusDownloading || task.Status == StatusQueued {
		return nil
	}
	var out []videoError
	add := func(rec upstreamErrorRecord) {
		if rec.BodyFile == "" {
			return
		}
		f, err := os.Open(filepath.Join(s.root, "upstream-errors", task.ID, rec.BodyFile))
		if err != nil {
			return
		}
		defer f.Close()
		body, err := io.ReadAll(io.LimitReader(f, 64<<10))
		if err == nil {
			if detail := parseVideoError(task, rec.Phase, rec.StatusCode, body); detail != nil {
				out = append(out, *detail)
			}
		}
	}
	latest := s.errorRecord(task, task.ErrorArchive, "")
	if latest.Phase == "create" {
		add(latest)
	} else if task.CreateErrorArchive != "" || task.ResponseStatus >= 400 {
		// Older tasks retained only the last query pointer, even after a failed submission.
		add(s.errorRecord(task, task.CreateErrorArchive, "create"))
	}
	if task.Video != nil && task.Video.Inbox.Failure != nil {
		out = append(out, *task.Video.Inbox.Failure)
	}
	if latest.Phase != "create" {
		add(latest)
	}
	if len(out) == 0 && task.Status == StatusFailed && task.ErrorCode == "" {
		// Pre-archive tasks may have only a compact response or the extracted message.
		body := task.ResponseSummary
		if len(body) == 0 && len(task.Response) <= 64<<10 {
			body = task.Response
		}
		detail := parseVideoError(task, "upstream", task.ResponseStatus, body)
		if detail == nil {
			detail = &videoError{Phase: "upstream"}
		}
		if msg := task.ErrorMessage; detail.Message == "" && msg != "upstream task failed" && msg != "upstream submission failed" && !strings.HasPrefix(msg, "upstream HTTP ") {
			detail.Message = videoErrorText(task, msg, 512)
		}
		if detail.Message != "" || detail.Code != "" || detail.HTTPStatus >= 400 {
			out = append(out, *detail)
		}
	}
	return out
}
