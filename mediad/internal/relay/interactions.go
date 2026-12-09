package relay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// The main site still supplies the chosen upstream and credential. This copy
// changes only the Gemini wire format; the group's stored schema stays intact.
func geminiInteractionsSchema(base *Schema, revision string) *Schema {
	s := *base
	if revision == "" {
		revision = "2026-05-20"
	}
	s.Mode = "sync"
	s.Upstream = UpstreamSpec{
		Create: CallSpec{Method: http.MethodPost, Path: "/v1beta/interactions", TimeoutSeconds: base.Upstream.Create.TimeoutSeconds},
		Query:  &CallSpec{Method: http.MethodGet, Path: "/v1beta/interactions/{task_id}", PollIntervalSeconds: 3, MaxPollSeconds: 3600},
	}
	s.Request = RequestSpec{BodyMode: "passthrough", Credential: map[string]string{"x-goog-api-key": "{credential}"}, HeaderParams: map[string]string{"Api-Revision": revision}}
	s.Response = ResponseSpec{TaskID: "id", Status: "status", Usage: UsageSpec{Quantity: "$result_files", Unit: UnitImage}, Result: map[string]string{"steps": "steps"}, ErrorMessage: "error.message"}
	s.TaskStates = TaskStatesSpec{Success: []string{"completed"}, Failure: []string{"failed", "cancelled"}}
	return &s
}

func interactionImageSize(params map[string]any) string {
	if format, ok := params["response_format"].(map[string]any); ok {
		if size, _ := format["image_size"].(string); size != "" {
			return size
		}
	}
	if generation, ok := params["generation_config"].(map[string]any); ok {
		if image, ok := generation["image_config"].(map[string]any); ok {
			if size, _ := image["image_size"].(string); size != "" {
				return size
			}
		}
	}
	return "1K"
}

// Save one complete interaction so normal file retention, recovery and billing
// also apply when the upstream returns named SSE events.
func collectInteractionSSE(raw []byte) ([]byte, error) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64<<10), 64<<20)
	interaction := map[string]any{}
	steps := map[int]map[string]any{}
	seen := map[string]bool{}
	var data []string
	completed := false
	consume := func() error {
		if len(data) == 0 {
			return nil
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &event); err != nil {
			return err
		}
		data = nil
		if id, _ := event["event_id"].(string); id != "" {
			if seen[id] {
				return nil
			}
			seen[id] = true
		}
		if value, ok := event["interaction"].(map[string]any); ok {
			for k, v := range value {
				interaction[k] = v
			}
		}
		indexValue, _ := event["index"].(float64)
		index := int(indexValue)
		switch event["event_type"] {
		case "step.start":
			if step, ok := event["step"].(map[string]any); ok {
				steps[index] = step
			}
		case "step.delta":
			delta, _ := event["delta"].(map[string]any)
			if steps[index] == nil {
				steps[index] = map[string]any{"type": "model_output"}
			}
			step := steps[index]
			if delta["type"] == "thought_signature" {
				step["signature"] = delta["signature"]
				step["type"] = "thought"
			} else if delta["type"] == "text" || delta["type"] == "image" {
				content, _ := step["content"].([]any)
				step["content"] = append(content, delta)
			}
		case "interaction.completed":
			completed = true
		case "error":
			return fmt.Errorf("upstream interaction stream failed")
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		} else if strings.TrimSpace(line) == "" {
			if err := consume(); err != nil {
				return nil, err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if err := consume(); err != nil {
		return nil, err
	}
	if !completed {
		return nil, fmt.Errorf("interaction.completed event missing")
	}
	if _, exists := interaction["steps"]; !exists {
		indices := make([]int, 0, len(steps))
		for index := range steps {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		ordered := make([]any, 0, len(indices))
		for _, index := range indices {
			ordered = append(ordered, steps[index])
		}
		interaction["steps"] = ordered
	}
	return json.Marshal(interaction)
}

func (h *RelayHandler) handleInteractionResult(w http.ResponseWriter, r *http.Request, task *Task, stream bool) {
	release, err := reserveSavedResults(r.Context(), task, true)
	if err != nil {
		writeError(w, 503, "memory_busy", err.Error())
		return
	}
	defer release()
	if err := h.tracker.loadSavedResults(r.Context(), task, true, false); err != nil {
		writeError(w, 503, "result_unavailable", "saved interaction unavailable")
		return
	}
	var out map[string]any
	if json.Unmarshal(task.Response, &out) != nil || out["id"] == nil || out["steps"] == nil {
		writeError(w, 502, "invalid_result", "interaction result missing")
		return
	}
	// A retained response must not return image bytes after file deletion.
	files := make(map[string]ResultFile, len(task.Files))
	for _, file := range task.Files {
		files[file.ID] = file
	}
	imageIndex := 0
	steps, _ := out["steps"].([]any)
	for _, value := range steps {
		step, _ := value.(map[string]any)
		if step["type"] != "model_output" {
			continue
		}
		content, _ := step["content"].([]any)
		kept := make([]any, 0, len(content))
		for _, value := range content {
			item, _ := value.(map[string]any)
			if item["type"] == "image" {
				file, exists := files[fmt.Sprintf("f%04d", imageIndex)]
				imageIndex++
				if !exists {
					continue
				}
				if _, hasURI := item["uri"]; hasURI {
					item["uri"] = formattedDownloadURL(file)
				}
			}
			kept = append(kept, value)
		}
		step["content"] = kept
	}
	h.publicResult(task, out)
	if !stream {
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	emit := func(event string, fields map[string]any) bool {
		fields["event_type"] = event
		data, err := json.Marshal(fields)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return false
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return true
	}
	if !emit("interaction.created", map[string]any{"interaction": map[string]any{"id": out["id"], "object": "interaction", "model": out["model"], "status": "in_progress"}}) {
		return
	}
	for index, value := range steps {
		step, _ := value.(map[string]any)
		start := make(map[string]any)
		for k, v := range step {
			if k != "content" && k != "signature" {
				start[k] = v
			}
		}
		if !emit("step.start", map[string]any{"index": index, "step": start}) {
			return
		}
		content, _ := step["content"].([]any)
		for _, delta := range content {
			if !emit("step.delta", map[string]any{"index": index, "delta": delta}) {
				return
			}
		}
		if signature, ok := step["signature"]; ok {
			if !emit("step.delta", map[string]any{"index": index, "delta": map[string]any{"type": "thought_signature", "signature": signature}}) {
				return
			}
		}
		if !emit("step.stop", map[string]any{"index": index}) {
			return
		}
	}
	delete(out, "steps")
	emit("interaction.completed", map[string]any{"interaction": out})
}
