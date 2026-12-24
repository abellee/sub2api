package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Values are stored as text so editing a numeric literal does not round it.
type UpstreamField struct {
	Domain        string `json:"domain"`
	Path          string `json:"path"`
	Field         string `json:"field"`
	Type          string `json:"type"`
	Value         string `json:"value"`
	Enabled       bool   `json:"enabled"`
	QueryByTaskID bool   `json:"query_by_task_id"`
}

func validateUpstreamFields(fields []UpstreamField) error {
	seen := make(map[[3]string]bool)
	for i := range fields {
		f := &fields[i]
		host, err := normalizeHost(f.Domain)
		if err != nil {
			return fmt.Errorf("第 %d 条上游字段规则：%w", i+1, err)
		}
		f.Domain = host
		f.Path = strings.TrimSpace(f.Path)
		f.Field = strings.TrimSpace(f.Field)
		if f.Path != "" && (!strings.HasPrefix(f.Path, "/") || strings.ContainsAny(f.Path, "?# \t\r\n")) {
			return fmt.Errorf("第 %d 条规则的接口路径应以 / 开头，不含参数", i+1)
		}
		if f.Field == "" {
			return fmt.Errorf("第 %d 条规则缺少字段名称", i+1)
		}
		valid := false
		switch f.Type {
		case "variable":
			valid = f.Value == "{model}" || f.Value == "{task_id}"
		case "string":
			valid = true
		case "number":
			var number json.Number
			valid = json.Unmarshal([]byte(f.Value), &number) == nil && number.String() == f.Value && f.Value != ""
		case "boolean":
			valid = f.Value == "true" || f.Value == "false"
		}
		if !valid {
			return fmt.Errorf("第 %d 条规则的字段值与类型不符", i+1)
		}
		if f.QueryByTaskID && (f.Type != "variable" || f.Value != "{task_id}") {
			return fmt.Errorf("第 %d 条规则需使用本站任务 ID 才能开启查单", i+1)
		}
		key := [3]string{host, f.Path, f.Field}
		if f.Enabled && seen[key] {
			return fmt.Errorf("第 %d 条规则与已启用的同域名、同接口字段重复", i+1)
		}
		if f.Enabled {
			seen[key] = true
		}
	}
	return nil
}

func (f UpstreamField) Resolve(taskID, model string) any {
	switch f.Type {
	case "variable":
		if f.Value == "{task_id}" {
			return taskID
		}
		return model
	case "number":
		return json.Number(f.Value)
	case "boolean":
		return f.Value == "true"
	default:
		return f.Value
	}
}
