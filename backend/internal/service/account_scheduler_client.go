package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	s "github.com/Wei-Shaw/sub2api/internal/scheduling"
)

// The only RPC runs on the background preference refresh. The gateway
// never delegates availability, sticky bindings, retries or slot admission.
func planPreferences(ctx context.Context, req s.Request) *monitorPreferences {
	p := &monitorPreferences{through: req.Through, groups: make(map[int64]map[int64]map[string]q.MonitorRating)}
	for _, e := range req.Accounts {
		if p.groups[e.Group] == nil {
			p.groups[e.Group] = map[int64]map[string]q.MonitorRating{}
		}
		if p.groups[e.Group][e.Account] == nil {
			p.groups[e.Group][e.Account] = map[string]q.MonitorRating{}
		}
		p.groups[e.Group][e.Account][e.Model] = q.MonitorRating{Through: req.Through, Score: e.Baseline(), Outputs: e.Outputs, Failures: e.Failed}
	}
	mode := os.Getenv("SCHEDULERD_MODE")
	if path := os.Getenv("SCHEDULERD_MODE_FILE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			slog.Warn("schedulerd mode unavailable, using local preferences")
			return p
		}
		mode = strings.TrimSpace(string(raw))
	}
	if mode == "" || mode == "off" {
		return p
	}
	if mode != "active" && mode != "shadow" {
		slog.Warn("invalid SCHEDULERD_MODE, using local preferences")
		return p
	}
	plan, err := fetchSchedule(ctx, req)
	if err != nil {
		slog.Warn("schedulerd unavailable, using local preferences", "mode", mode, "error", err)
		return p
	}
	changed, focusChanges := 0, 0
	for _, r := range plan.Ratings {
		m := p.groups[r.Group][r.Account]
		old := m[r.Model]
		if old.Score != *r.Score {
			changed++
		}
		if mode == "active" {
			old.Score = *r.Score
			old.Bias = r.Bias
			m[r.Model] = old
		}
	}
	if mode == "active" {
		p.trials = make(map[s.Source]*q.TrialPlan, len(plan.Trials))
	}
	for i, a := range plan.Trials {
		if a.Focused != req.Trials[i].Focused {
			focusChanges++
		}
		if mode == "active" {
			p.trials[a.Source] = &q.TrialPlan{Through: plan.Through, Focused: a.Focused, Weight: a.Weight}
		}
	}
	slog.Info("schedulerd plan validated", "mode", mode, "through", plan.Through, "ratings", len(plan.Ratings), "changed_scores", changed, "trial_sources", len(plan.Trials), "changed_focus", focusChanges)
	return p
}

func fetchSchedule(ctx context.Context, req s.Request) (s.Plan, error) {
	var plan s.Plan
	url, token := strings.TrimRight(os.Getenv("SCHEDULERD_URL"), "/"), os.Getenv("SCHEDULERD_TOKEN")
	if url == "" || len(token) < 32 {
		return plan, errors.New("missing schedulerd URL or token")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return plan, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/v1/plan", bytes.NewReader(body))
	if err != nil {
		return plan, errors.New("invalid schedulerd URL")
	}
	call.Header.Set("Authorization", "Bearer "+token)
	call.Header.Set("Content-Type", "application/json")
	res, err := qualityHTTP.Do(call)
	if err != nil {
		return plan, errors.New("schedulerd request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return plan, fmt.Errorf("schedulerd status %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, s.MaxBytes+1))
	if err != nil || len(raw) > s.MaxBytes || json.Unmarshal(raw, &plan) != nil {
		return plan, errors.New("invalid schedulerd response")
	}
	return plan, validateSchedule(req, plan, time.Now().Unix())
}

// The wire order is part of v1. Reject partial plans before applying any score.
func validateSchedule(req s.Request, p s.Plan, now int64) error {
	if p.Version != s.Version || p.Through != req.Through || p.Through > now || now-p.Through >= s.Lifetime || len(p.Ratings) != len(req.Accounts) || len(p.Trials) != len(req.Trials) {
		return errors.New("outdated or incomplete schedule")
	}
	for i, r := range p.Ratings {
		if r.Key != req.Accounts[i].Key || r.Score == nil || *r.Score < 0 || *r.Score > 100 || r.Bias == nil || *r.Bias < -.7 || *r.Bias > .3 {
			return errors.New("incorrect account rating")
		}
	}
	type counts struct{ total, focused int }
	groups := map[int64]counts{}
	for i, a := range p.Trials {
		if a.Source != req.Trials[i].Source || a.Weight < 1 || a.Weight > 5 {
			return errors.New("invalid trial assignment")
		}
		c := groups[a.Group]
		c.total++
		if a.Focused {
			c.focused++
		}
		groups[a.Group] = c
	}
	for _, c := range groups {
		if c.focused != min(2, c.total) {
			return errors.New("incorrect number of trial sources")
		}
	}
	return nil
}
