package qualityd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func postInstant(t *testing.T, s *Server, in Input) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"URL": in.URL, "Key": in.Key, "Prompt": in.Prompt, "Answer": in.Answer,
		"Job": map[string]any{"Name": "candidate", "Plan": in.Job.Plan},
	})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", Prefix+"instant", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestInstantErrors(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test-token", "")
	require.NoError(t, err)
	defer s.Close()
	p := DefaultPlan()
	p.Model, p.Candy = "model", "score"
	for _, tc := range []struct {
		name, want string
		change     func(*Input)
	}{
		{"scheme", "评分方案不存在", func(in *Input) { in.Job.Plan.Scheme = "removed" }},
		{"http", "HTTPS", func(in *Input) { in.URL = "http://example.invalid" }},
		{"credentials", "账号密码", func(in *Input) { in.URL = "https://u:secret@example.invalid" }},
		{"query", "查询参数", func(in *Input) { in.URL += "?key=secret" }},
		{"fragment", "# 片段", func(in *Input) { in.URL += "#secret" }},
		{"key", "上游 API Key", func(in *Input) { in.Key = "  " }},
		{"length", "32768 字节", func(in *Input) { in.Prompt = strings.Repeat("糖", 10923) }},
		{"prompt", "题目及答案", func(in *Input) { in.Prompt = " " }},
		{"answer", "题目及答案", func(in *Input) { in.Answer = "\n" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := Input{URL: "https://example.invalid/v1", Key: "secret", Prompt: "secret-question", Answer: "secret-answer", Job: Job{Plan: p}}
			tc.change(&in)
			w := postInstant(t, s, in)
			require.Equal(t, 400, w.Code)
			require.Contains(t, w.Body.String(), tc.want)
			require.NotContains(t, w.Body.String(), "secret")
			require.Empty(t, s.runs)
		})
	}
}

func TestInstantHTTPS(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test-token", "")
	require.NoError(t, err)
	defer s.Close()
	mockDubias(t, nil, func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://example.invalid/v1/responses" || req.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("unexpected instant probe endpoint or authorization")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`))}, nil
	})
	p := DefaultPlan()
	p.Model, p.Scheme, p.Rounds = "model", "新账号筛选", 1
	for _, addr := range []string{"https://example.invalid", "https://example.invalid/v1"} {
		in := Input{URL: addr, Key: "fixture", Job: Job{Plan: p}}
		if strings.HasSuffix(addr, "/v1") {
			in.Prompt = strings.Repeat("x", 32769) // Candy is disabled.
		}
		w := postInstant(t, s, in)
		require.Equal(t, 200, w.Code, w.Body.String())
		var response struct{ Data string }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		require.NotEmpty(t, response.Data)
		var result Result
		require.Eventually(t, func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return fetch(s.db, "result", response.Data, &result) == nil && result.ID == response.Data
		}, 3*time.Second, 10*time.Millisecond)
		require.Empty(t, result.Error)
		require.Equal(t, "candidate", result.Name)
		require.Equal(t, p.Scheme, result.Scheme)
		require.Len(t, result.Turns, 1)
	}
}
