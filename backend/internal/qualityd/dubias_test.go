package qualityd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type testDetector func([]lmfpd.Output, bool) (*lmfpd.Analysis, error)

func (testDetector) BuiltAt() string { return "bank-version" }
func (f testDetector) Analyze(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
	return f(outputs, strict)
}

func mockDubias(t *testing.T, detector testDetector, transport transportFn) {
	old, client := LoadDubias, Client
	t.Cleanup(func() { LoadDubias, Client = old, client })
	LoadDubias = func(context.Context) (DubiasDetector, error) { return detector, nil }
	Client = &http.Client{Transport: transport}
}

func TestDubiasProbe(t *testing.T) {
	for _, protocol := range []string{"responses", "chat"} {
		t.Run(protocol, func(t *testing.T) {
			p := DefaultPlan()
			p.Rounds, p.Model, p.Protocol, p.Dubias, p.Prices = 1, "alias", protocol, true, [3]float64{2, 1, 6}
			in := Input{URL: "https://example.invalid", Key: "secret", Upstream: "upstream-m", Job: Job{Plan: p}}
			sessions := map[string]bool{}
			var prompt string
			mockDubias(t, func(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
				require.False(t, strict)
				require.Len(t, outputs, 3)
				for _, v := range outputs {
					require.Equal(t, "private reply", v.Text)
					require.Positive(t, v.ExpectedCount)
				}
				prob := .96
				return &lmfpd.Analysis{Decision: "scored", UsedOutputs: 3, Probability: &prob, Results: []lmfpd.AnalysisResult{{Model: "Upstream-M", Probability: &prob}}, Diagnostics: []lmfpd.Diagnostic{{Accepted: true, ParsedNumbers: 305}}}, nil
			}, func(req *http.Request) (*http.Response, error) {
				session := req.Header.Get("session_id")
				require.NotEmpty(t, session)
				require.False(t, sessions[session])
				sessions[session] = true
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				body := gjson.ParseBytes(raw)
				require.Equal(t, "upstream-m", body.Get("model").String())
				content, limit := "input", "max_output_tokens"
				if protocol == "chat" {
					content, limit = "messages", "max_completion_tokens"
					require.Equal(t, "/v1/chat/completions", req.URL.Path)
				} else {
					require.Equal(t, "/v1/responses", req.URL.Path)
					require.Equal(t, gjson.False, body.Get("store").Type)
				}
				require.Len(t, body.Get(content).Array(), 1)
				if len(sessions) > 1 {
					require.False(t, body.Get(limit).Exists(), "Dubias requests must not impose an output-token cap")
					prompt = body.Get(content + ".0.content").String()
					require.NotEmpty(t, prompt)
					require.NotContains(t, prompt, "private reply")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"private reply"}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`))}, nil
			})
			r := Probe(context.Background(), in)
			require.Empty(t, r.Error)
			require.Len(t, r.Turns, 1)
			require.Len(t, sessions, 4)
			require.Equal(t, 4, r.Calls)
			require.Equal(t, 400, r.Input)
			require.Equal(t, 40, r.Output)
			require.InDelta(t, .00104, r.Cost, 1e-10)
			require.Equal(t, 100., r.Data["dubias"])
			require.NotContains(t, r.Data, "cache")
			require.Equal(t, float64(r.Turns[0].Duration), r.Data["duration"])
			require.Equal(t, "匹配", r.Dubias.Status)
			require.Equal(t, 3, r.Dubias.Calls)
			require.Equal(t, "bank-version", r.Dubias.BuiltAt)
			require.True(t, r.Dubias.Samples[0].Accepted)
			raw, err := json.Marshal(r)
			require.NoError(t, err)
			for _, s := range []string{in.Key, prompt, "private reply", "fingerprint"} {
				require.NotContains(t, string(raw), s)
			}
		})
	}
}

func TestDubiasJudgment(t *testing.T) {
	for _, tc := range []struct {
		decision, model string
		n               int
		probability     float64
		status          string
		value           int
	}{
		{"scored", "a", 3, .80, "匹配", 100},
		{"scored", "d", 3, .91, "疑似不匹配", 0},
		{"scored", "unlisted", 3, .98, "目标模型未收录", -1},
		{"scored", "a", 3, .79, "首选概率低于 80%", -1},
		{"partial", "a", 2, 0, "有效样本不足", -1},
		{"not_model", "a", 3, 0, "数字序列不符合模型样本特征", -1},
		{"scored", "a", 3, 0, "没有校准概率", -1},
	} {
		a := &lmfpd.Analysis{Decision: tc.decision, UsedOutputs: tc.n, Results: []lmfpd.AnalysisResult{{Model: "a"}, {Model: "b"}, {Model: "c"}, {Model: "d"}}}
		if tc.probability > 0 {
			a.Probability = &tc.probability
		}
		d := DubiasResult{Expected: tc.model}
		data := map[string]float64{}
		d.evaluate(a, data)
		require.Equal(t, tc.status, d.Status)
		require.Len(t, d.Candidates, 3)
		if tc.model == "d" {
			require.Equal(t, 4, d.ExpectedRank)
		}
		if tc.value < 0 {
			require.Empty(t, data)
		} else {
			require.Equal(t, map[string]float64{"dubias": float64(tc.value)}, data)
		}
	}
}

func TestDubiasFailure(t *testing.T) {
	p := DefaultPlan()
	p.Model = "m"
	in := Input{URL: "https://example.invalid", Key: "secret", Job: Job{Plan: p}}
	calls := 0
	mockDubias(t, func(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
		require.Len(t, outputs, 1)
		return &lmfpd.Analysis{UsedOutputs: 1, Decision: "partial", Results: []lmfpd.AnalysisResult{{Model: "m"}}}, nil
	}, func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"output":[{"content":[{"text":"partial answer"}]}]}`))}, nil
		}
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader("private failure"))}, nil
	})
	r := Result{Data: map[string]float64{"success": 100}}
	r.detectDubias(context.Background(), in)
	require.Equal(t, 2, r.Calls)
	require.True(t, r.Unpriced)
	require.Equal(t, 1, r.Dubias.Used)
	require.Equal(t, "第 2 份指纹请求失败，HTTP 429", r.Dubias.Status)
	require.Equal(t, 100., r.Data["success"])
	require.NotContains(t, r.Data, "dubias")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.detectDubias(ctx, in)
	require.Equal(t, "检测已停止", r.Dubias.Status)
	LoadDubias = func(context.Context) (DubiasDetector, error) { return nil, errors.New("private error") }
	r.detectDubias(context.Background(), in)
	require.Equal(t, "指纹库加载失败", r.Dubias.Status)
	require.Equal(t, 2, calls)
}

func TestDubiasRetiresLegacyGrade(t *testing.T) {
	old := Grade{Known: true, Parts: map[string]float64{"fingerprint": 100}}
	row := Row{Reference: &old, Grade: old, Trial: &Trial{Passes: 2}, Last: &Result{Data: map[string]float64{"fingerprint": 100}}}
	row.retireFingerprint()
	require.Nil(t, row.Reference)
	require.False(t, row.Known)
	require.Zero(t, row.Trial.Passes)
	require.Equal(t, 100., row.Last.Data["fingerprint"])
	row.Trial.Passes = 1
	row.Last.Dubias = &DubiasResult{Used: 3}
	row.Reference = &Grade{Known: true, Parts: map[string]float64{"dubias": 100}}
	row.retireFingerprint()
	require.Equal(t, 1, row.Trial.Passes)
	require.NotNil(t, row.Reference)
}

func TestDubiasBudgetAndUpgrade(t *testing.T) {
	p := DefaultPlan()
	p.Prices = [3]float64{8, .4, 40}
	n, base := p.reserve(0)
	require.Equal(t, p.Rounds, n)
	p.Dubias = true
	calls, cost := p.reserve(0)
	require.Equal(t, n+3, calls)
	require.InDelta(t, 3.*(1024*8+8192*40)/1e6, cost-base, 1e-9)
	c := Defaults()
	s := &c.Schemes[0]
	s.Bounds["fingerprint"] = [2]float64{95, 15}
	delete(s.Bounds, "dubias")
	s.Weights["fingerprint"] = 7
	delete(s.Weights, "dubias")
	s.Gates["fingerprint"] = 65
	s.Disabled = []string{"fingerprint"}
	c.upgradeSchemes()
	require.Equal(t, [2]float64{95, 15}, s.Bounds["dubias"])
	require.Equal(t, 7., s.Weights["dubias"])
	require.Equal(t, 65., s.Gates["dubias"])
	require.Equal(t, []string{"dubias"}, s.Disabled)
	require.NotContains(t, s.Bounds, "fingerprint")
	require.NotContains(t, s.Weights, "fingerprint")
	require.NotContains(t, s.Gates, "fingerprint")
	s.Disabled = nil
	data := activeMeans([]map[string]float64{{"fingerprint": 100}, {"dubias": 0}})
	require.Equal(t, map[string]float64{"dubias": 0}, data)
	require.True(t, s.Grade(p, data).Excluded)
	p.Dubias = false
	require.False(t, s.Grade(p, data).Excluded)
	require.False(t, s.Grade(p, data).Known)
}

func TestDubiasFailureReasons(t *testing.T) {
	for _, tc := range []struct {
		event, reason string
		transient     bool
	}{
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`, "达到上游输出上限", false},
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"content_filter"}}}`, "上游内容过滤", false},
		{`{"type":"response.failed","response":{"error":{"code":"rate_limit_exceeded","message":"secret"}}}`, "上游限流", false},
		{`{"type":"response.failed","response":{"error":{"code":"secret"}}}`, "上游报告失败（response.failed）", false},
		{`{"type":"response.incomplete"}`, "上游标记未完成（response.incomplete）", false},
		{`{"type":"error","code":"stream_read_error"}`, "上游流式连接中断", true},
		{`{"error":{"type":"server_error","message":"secret"}}`, "上游服务暂时异常", true},
		{`{"type":"error","code":"secret","message":"secret"}`, "上游返回错误（error）", false},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			mockDubias(t, nil, func(*http.Request) (*http.Response, error) {
				return fingerprintStream("data: " + tc.event + "\n\n"), nil
			})
			in := Input{URL: "https://example.invalid"}
			turn, _ := in.call(context.Background(), nil, "s", 0)
			require.Equal(t, tc.reason, turn.Error)
			require.Equal(t, tc.transient, turn.transient)
			raw, err := json.Marshal(turn)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "secret")
		})
	}
}

func fingerprintStream(raw string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(raw))}
}

func TestMonitorOAuthHeaderlessResponses(t *testing.T) {
	mockDubias(t, func(outputs []lmfpd.Output, _ bool) (*lmfpd.Analysis, error) {
		require.Len(t, outputs, 3)
		for _, output := range outputs {
			require.Equal(t, "123", output.Text)
		}
		prob := .99
		return &lmfpd.Analysis{Decision: "scored", UsedOutputs: 3, Probability: &prob, Results: []lmfpd.AnalysisResult{{Model: "m"}}}, nil
	}, nil)
	in := Input{Prompt: "candy?", Answer: "1", Job: Job{Plan: Plan{Model: "m", Protocol: "responses", Tokens: 2048, Rounds: 1}}}
	in.Responses = func(_ context.Context, body map[string]any, _ string) (*http.Response, error) {
		answer := "123"
		input, ok := body["input"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, input)
		message, ok := input[0].(map[string]any)
		require.True(t, ok)
		if message["content"] == in.Prompt {
			answer = "<final_answer>1</final_answer>"
		}
		resp := fingerprintStream("event: response.created\ndata: {\"response\":{\"status\":\"in_progress\"}}\n\n" +
			"event: response.completed\n" +
			`data: {"response":{"output":[{"type":"message","content":[{"type":"output_text","text":"` + answer + `"}]}],"usage":{"input_tokens":10,"output_tokens":2}}}` + "\n\n")
		resp.Header = nil
		return resp, nil
	}
	r := MonitorProbe(t.Context(), in, nil)
	require.Empty(t, r.Error)
	require.True(t, MonitorPassed(r))
	require.Equal(t, 5, r.Calls)
	require.Equal(t, 50, r.Input)
	require.Equal(t, 10, r.Output)
	require.Len(t, r.Turns, 1)
	require.Positive(t, r.Turns[0].First)
}

func TestMonitorOAuthResponseFormats(t *testing.T) {
	const item = `data: {"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":"ok"}]}}` + "\n\n"
	const delta = `data: {"type":"response.output_text.delta","delta":"ok"}` + "\n\n"
	const done = `data: {"type":"response.done","response":{"status":"completed"}}`
	for _, tc := range []struct{ name, header, body, answer, failure string }{
		{"item only", "application/json", "\r\n: ping\n\n" + item + done, "ok", ""},
		{"no duplicate", "", delta + item + done, "ok", ""},
		{"terminal text", "", "event: response.done\ndata: " + `{"response":{"output_text":"ok"}}`, "ok", ""},
		{"json mislabeled", "text/event-stream", `{"output_text":"data: ok"}`, "data: ok", ""},
		{"no terminal", "", delta, "ok", "流式响应缺少结束标记"},
		{"cancelled", "", item + `data: {"type":"response.done","response":{"status":"cancelled"}}`, "", "上游已取消响应"},
		{"reasoning only", "", `data: {"type":"response.output_item.done","item":{"type":"reasoning","content":[{"text":"secret"}]}}` + "\n\n" + done, "", "上游未返回可见正文"},
		{"empty", "", "", "", "上游返回空响应"},
		{"invalid", "", "error secret", "", "上游响应格式无法识别"},
		{"broken stream", "", "data: {\"type\":\"response.completed\"", "", "上游流式响应格式异常"},
		{"truncated json", "", `{"output_text":"ok"`, "", "上游响应格式无法识别"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := Input{Job: Job{Plan: Plan{Protocol: "responses"}}}
			in.Responses = func(context.Context, map[string]any, string) (*http.Response, error) {
				resp := fingerprintStream(tc.body)
				resp.Header.Set("Content-Type", tc.header)
				return resp, nil
			}
			turn, answer := in.call(t.Context(), nil, "probe", 0)
			require.Equal(t, tc.answer, answer)
			require.Equal(t, tc.failure, turn.Error)
		})
	}
}

func TestDubiasMonitorRetry(t *testing.T) {
	for _, tc := range []struct {
		name        string
		retry       bool
		failures    map[int]bool
		calls, used int
		status      string
	}{
		{"default", false, map[int]bool{2: true}, 2, 1, "第 2 份指纹请求失败，上游服务暂时异常"},
		{"recovered", true, map[int]bool{2: true}, 4, 3, "匹配"},
		{"failed again", true, map[int]bool{3: true, 4: true}, 4, 2, "第 3 份指纹请求失败，上游服务暂时异常"},
		{"once per round", true, map[int]bool{1: true, 4: true}, 4, 2, "第 3 份指纹请求失败，上游服务暂时异常"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var prompts []string
			mockDubias(t, func(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
				require.Len(t, outputs, tc.used)
				for _, o := range outputs {
					require.Equal(t, "123", o.Text)
				}
				prob := .99
				return &lmfpd.Analysis{Decision: "scored", UsedOutputs: len(outputs), Probability: &prob, Results: []lmfpd.AnalysisResult{{Model: "m"}}}, nil
			}, func(req *http.Request) (*http.Response, error) {
				b, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				prompt := gjson.GetBytes(b, "input.0.content").String()
				if prompt == "candy?" || strings.Contains(prompt, "概述降雨") {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"output":[{"content":[{"text":"<final_answer>1</final_answer>"}]}]}`))}, nil
				}
				prompts = append(prompts, prompt)
				if tc.failures[len(prompts)] {
					return fingerprintStream(`data: {"type":"response.output_text.delta","delta":"secret"}

event: response.failed
data: {"response":{"error":{"code":"server_error","message":"secret"},"usage":{"input_tokens":11,"output_tokens":5}}}

`), nil
				}
				return fingerprintStream(`event: response.completed
data: {"response":{"output":[{"type":"reasoning","content":[{"text":"secret"}]},{"type":"message","content":[{"type":"output_text","text":"123"}]}],"usage":{"input_tokens":10,"output_tokens":2}}}

`), nil
			})
			in := Input{URL: "https://example.invalid", Key: "secret", Prompt: "candy?", Answer: "1", RetryDubias: tc.retry, Job: Job{Plan: Plan{Model: "m", Protocol: "responses", Tokens: 2048, Rounds: 1}}}
			r := MonitorProbe(context.Background(), in, nil)
			require.Equal(t, tc.status, r.Dubias.Status)
			require.Equal(t, tc.calls, r.Dubias.Calls)
			require.Equal(t, tc.calls+1+len(r.Turns), r.Calls)
			require.Equal(t, tc.used == 3, len(r.Turns) == 1)
			require.Equal(t, tc.used, r.Dubias.Used)
			require.Equal(t, tc.calls*10+len(tc.failures), r.Input)
			require.Equal(t, tc.calls*2+3*len(tc.failures), r.Output)
			if tc.retry {
				require.Contains(t, r.Dubias.Retry, "补试 1 次")
				for i := 1; i < len(prompts); i++ {
					if tc.failures[i] {
						require.Equal(t, prompts[i-1], prompts[i])
						break
					}
				}
			} else {
				require.Empty(t, r.Dubias.Retry)
			}
			if tc.used < 3 {
				require.NotContains(t, r.Data, "dubias")
			} else {
				require.Equal(t, 100., r.Data["dubias"])
			}
			raw, err := json.Marshal(r)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "secret")
		})
	}
}
