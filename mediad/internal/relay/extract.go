package relay

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

func videoSeconds(value any) float64 {
	n, _ := value.(float64)
	if s, ok := value.(string); ok {
		n, _ = strconv.ParseFloat(strings.TrimSpace(s), 64)
	}
	if n > 0 && n <= math.MaxInt32 {
		return n
	}
	return 0
}

// ResolvePath 按点路径取值,支持数组下标:"data.result.data.image_urls"、"items.0.url"。
func ResolvePath(data any, path string) (any, bool) {
	cur := data
	for _, seg := range strings.Split(strings.TrimSpace(path), ".") {
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// ExtractTaskID 从异步创建响应中取上游任务号。
func ExtractTaskID(schema *Schema, respBody []byte) (string, error) {
	if schema.Response.TaskID == "" {
		return "", fmt.Errorf("schema has no response.task_id")
	}
	var data any
	if err := json.Unmarshal(respBody, &data); err != nil {
		return "", fmt.Errorf("upstream create response is not JSON: %w", err)
	}
	v, ok := ResolvePath(data, schema.Response.TaskID)
	if !ok {
		return "", fmt.Errorf("task_id path %q not found in create response", schema.Response.TaskID)
	}
	switch s := v.(type) {
	case string:
		if strings.TrimSpace(s) == "" {
			return "", fmt.Errorf("task_id at %q is empty", schema.Response.TaskID)
		}
		return s, nil
	case float64:
		return strconv.FormatInt(int64(s), 10), nil
	default:
		return "", fmt.Errorf("task_id at %q has unsupported type %T", schema.Response.TaskID, v)
	}
}

// ExtractStatus 从查询响应中取状态字符串。
func ExtractStatus(schema *Schema, respBody []byte) (string, bool, error) {
	status, err := extractQuery(schema, respBody, nil)
	return status, err == nil, err
}

func extractQuery(schema *Schema, respBody []byte, task *Task) (string, error) {
	var data any
	if err := json.Unmarshal(respBody, &data); err != nil {
		return "", fmt.Errorf("upstream query response is not JSON: %w", err)
	}
	v, ok := ResolvePath(data, schema.Response.Status)
	if !ok {
		return "", fmt.Errorf("status path %q not found in query response", schema.Response.Status)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("status at %q is not a string", schema.Response.Status)
	}
	if task != nil {
		// Progress normally sits next to status. Missing samples retain the last value.
		path := schema.Response.Status
		for _, key := range []string{path[:strings.LastIndexByte(path, '.')+1] + "progress", "progress", "data.progress"} {
			raw, found := ResolvePath(data, key)
			if !found {
				continue
			}
			value, numeric := raw.(float64)
			if str, ok := raw.(string); ok {
				number := strings.TrimSuffix(strings.TrimSpace(str), "%")
				parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
				value, numeric = parsed, err == nil
			}
			if numeric && value >= 0 && value <= 100 {
				if task.Progress == nil || *task.Progress != value {
					task.Progress = &value
				}
				break
			}
		}
	}
	return s, nil
}

// ClassifyStatus 把上游状态串归一为 sub2api 三态。
func ClassifyStatus(schema *Schema, status string) string {
	switch {
	case schema.IsTerminalSuccess(status):
		return "succeeded"
	case schema.IsTerminalFailure(status):
		return "failed"
	default:
		return "processing"
	}
}

// ExtractUsage 按schema 提取计费用量。
// Quantity 为数字时用固定量;为字符串时按点路径提取:
// 数值直接用,数组取长度(如 image_urls 的张数)。
func ExtractUsage(schema *Schema, respBody []byte) (float64, string, error) {
	return extractTaskUsage(schema, nil, respBody)
}

func extractTaskUsage(schema *Schema, task *Task, respBody []byte) (float64, string, error) {
	spec := schema.Response.Usage
	unit := usageUnit(schema)
	switch q := spec.Quantity.(type) {
	case float64:
		return q, unit, nil
	case int:
		return float64(q), unit, nil
	case string:
		if q == "$result_files" {
			var refs []string
			collectResultRefs(ExtractResult(schema, respBody), "", &refs)
			return float64(len(refs)), unit, nil
		}
		var data any
		if err := json.Unmarshal(respBody, &data); err != nil {
			return 0, unit, fmt.Errorf("usage source response is not JSON: %w", err)
		}
		v, found := ResolvePath(data, q)
		if !found {
			// Only a missing field permits fallback. Never replace an invalid provider value.
			if task == nil || spec.FallbackParameter == "" {
				return 0, unit, fmt.Errorf("usage path %q not found", q)
			}
			v = task.Parameters[spec.FallbackParameter]
			if unit != UnitSecond {
				n, ok := v.(float64)
				if !ok || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
					return 0, unit, fmt.Errorf("usage path %q not found", q)
				}
				return n, unit, nil
			}
		}
		if unit == UnitSecond {
			n := videoSeconds(v)
			if n == 0 {
				return 0, unit, fmt.Errorf("invalid video duration for %q", q)
			}
			if task != nil {
				task.DurationSource = "upstream"
				if !found {
					task.DurationSource = "request"
				}
			}
			return n, unit, nil
		}
		switch n := v.(type) {
		case float64:
			return n, unit, nil
		case []any:
			return float64(len(n)), unit, nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			if err != nil {
				return 0, unit, fmt.Errorf("usage path %q value %q is not numeric", q, n)
			}
			return f, unit, nil
		default:
			return 0, unit, fmt.Errorf("usage path %q has unsupported type %T", q, v)
		}
	default:
		return 0, unit, fmt.Errorf("usage.quantity must be number or path string, got %T", spec.Quantity)
	}
}

// ExtractResult 按 schema.Response.Result 提取命名结果。
func ExtractResult(schema *Schema, respBody []byte) map[string]any {
	out := map[string]any{}
	if len(schema.Response.Result) == 0 {
		return out
	}
	var data any
	if err := json.Unmarshal(respBody, &data); err != nil {
		return out
	}
	for name, path := range schema.Response.Result {
		if v, ok := ResolvePath(data, path); ok {
			out[name] = v
		}
	}
	return out
}

// ExtractErrorMessage 提取失败响应中的错误信息(可选能力)。
func ExtractErrorMessage(schema *Schema, respBody []byte) string {
	if schema.Response.ErrorMessage == "" {
		return ""
	}
	var data any
	if err := json.Unmarshal(respBody, &data); err != nil {
		return ""
	}
	if v, ok := ResolvePath(data, schema.Response.ErrorMessage); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
