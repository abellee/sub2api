package relay

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const happyWanProvider = "https://shoulingai.du4s.com"

// Persist the charge with the completed task so retries reuse the same seconds.
func (t *Tracker) happyWanUsage(task *Task, generated *Usage) *Usage {
	model := strings.TrimPrefix(strings.ToLower(task.Model), "jm-")
	if !strings.HasPrefix(model, "happywan-") || strings.TrimRight(task.UpstreamURL, "/") != happyWanProvider ||
		task.UpstreamTaskID == "" || task.Credential == "" || task.ManualSettlement != nil {
		return generated
	}
	total := t.happyWanSeconds(task, model)
	if total == 0 {
		t.logger.Printf("HappyWan task %s: no matching billed seconds, using generation duration", task.ID)
		return generated
	}
	if generated == nil || generated.Quantity <= 0 {
		generated = &Usage{Unit: UnitSecond, Quantity: total}
	}
	generated.VideoTotalSeconds = total
	return generated
}

func (t *Tracker) happyWanSeconds(task *Task, model string) float64 {
	ctx, cancel := context.WithTimeout(t.ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, happyWanProvider+"/api/log/token", nil)
	if err != nil {
		return 0
	}
	req.Header.Set("Authorization", "Bearer "+task.Credential)
	req.Header.Set("Accept", "application/json")
	client := http.Client{Transport: t.client.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0
	}
	var logs struct {
		Success bool `json:"success"`
		Data    []struct {
			Type  int    `json:"type"`
			Model string `json:"model_name"`
			Other string `json:"other"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&logs) != nil || !logs.Success {
		return 0
	}
	for _, row := range logs.Data {
		// Only consumption records from this task, never refunds or another generation.
		if row.Type != 2 || strings.TrimPrefix(row.Model, "jm-") != model {
			continue
		}
		var details struct {
			TaskID string `json:"task_id"`
			Facts  struct {
				Seconds float64 `json:"video_seconds"`
			} `json:"usage_facts"`
		}
		if json.Unmarshal([]byte(row.Other), &details) == nil && details.TaskID == task.UpstreamTaskID && details.Facts.Seconds > 0 && details.Facts.Seconds <= math.MaxInt32 {
			return details.Facts.Seconds
		}
	}
	return 0
}
