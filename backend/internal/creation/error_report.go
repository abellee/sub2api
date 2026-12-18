package creation

import (
	"regexp"
	"strings"
)

var taskID = regexp.MustCompile(`^mtask_[a-zA-Z0-9_-]{1,58}$`)

// ErrorReport is the private transport's allowlist. It deliberately cannot carry
// headers, arbitrary SDK errors, prompts, upload proofs or reference links.
type ErrorReport struct {
	Code      string `json:"code"`
	Field     string `json:"field,omitempty"`
	Tool      string `json:"tool"`
	Operation string `json:"operation_id,omitempty"`
	Task      string `json:"task_id,omitempty"`
	Model     string `json:"model,omitempty"`
}

func (r ErrorReport) Safe() ErrorReport {
	if !operationID.MatchString(r.Operation) || strings.HasPrefix(r.Operation, "sk-") {
		r.Operation = ""
	}
	if !taskID.MatchString(r.Task) {
		r.Task = ""
	}
	if !modelName.MatchString(r.Model) || len(r.Model) > 100 || strings.HasPrefix(r.Model, "sk-") {
		r.Model = ""
	}
	if !modelName.MatchString(r.Field) || len(r.Field) > 48 || strings.HasPrefix(r.Field, "sk-") {
		r.Field = ""
	}
	if !modelName.MatchString(r.Tool) || len(r.Tool) > 64 || !strings.HasPrefix(r.Tool, "media_") && r.Tool != "mcp_request" && r.Tool != "auth" {
		r.Tool = "unknown"
	}
	return r
}
