package qualityd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/iqdetectd"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tiktoken-go/tokenizer"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Input only lives for the lifetime of a single run. Never serialize it in a result.
type Input struct {
	// Only the gateway can supply a local, authenticated Responses transport.
	Responses                          func(context.Context, map[string]any, string) (*http.Response, error) `json:"-"`
	RetryDubias                        bool                                                                  `json:"-"`
	URL, Key, Prompt, Answer, Upstream string
	Job                                Job
}

var codec = sync.OnceValues(func() (tokenizer.Codec, error) { return tokenizer.Get(tokenizer.O200kBase) })

func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("接口地址无效，请填写完整的 HTTPS 地址，例如 https://api.example.com/v1")
	}
	if u.User != nil || strings.ContainsAny(raw, "?#") {
		return errors.New("接口地址不能包含账号密码、查询参数或 # 片段，请将密钥单独填写")
	}
	return nil
}
func publicDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 12 * time.Second}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("198.18.0.0/15").Contains(ip) || netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
			continue
		}
		if c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); e == nil {
			return c, nil
		}
	}
	return nil, errors.New("公网连接失败")
}

var Client = &http.Client{Transport: &http.Transport{DialContext: publicDial, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 60 * time.Second}, Timeout: 150 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (in Input) model() string {
	if in.Upstream != "" {
		return in.Upstream
	}
	return in.Job.Plan.Model
}

// Never persist arbitrary error codes or provider messages.
func (t *Turn) responseFailure(ev, obj gjson.Result, typ string) {
	kind := obj.Get("incomplete_details.reason").String()
	if kind == "" {
		kind = obj.Get("error.code").String()
	}
	if kind == "" {
		kind = ev.Get("error.code").String()
	}
	if kind == "" {
		kind = ev.Get("code").String()
	}
	if kind == "" {
		kind = obj.Get("error.type").String()
	}
	if kind == "" {
		kind = ev.Get("error.type").String()
	}
	t.Owner = Cause("provider", "upstream", kind, 0, false, false)
	switch kind {
	case "max_output_tokens", "max_tokens", "length":
		t.Error = "达到上游输出上限"
	case "content_filter", "content_policy_violation", "safety", "refusal":
		t.Error = "上游内容过滤"
	case "rate_limit_exceeded", "rate_limit_error", "slow_down":
		t.Error = "上游限流"
	case "insufficient_quota", "insufficient_balance":
		t.Error = "上游额度不足"
	case "invalid_api_key", "invalid_api_key_error", "authentication_error", "permission_error":
		t.Error = "上游鉴权失败"
	case "invalid_request_error", "invalid_request", "unsupported_parameter", "context_length_exceeded":
		t.Error = "上游拒绝请求参数"
	case "server_error", "internal_server_error", "service_unavailable", "server_is_overloaded", "overloaded_error":
		t.Error, t.transient = "上游服务暂时异常", true
	case "timeout", "request_timeout", "upstream_timeout":
		t.Error, t.transient = "上游超时", true
	default:
		switch {
		case interrupted(kind):
			t.Error, t.transient = "上游流式连接中断", true
		case typ == "response.incomplete" || obj.Get("status").String() == "incomplete":
			t.Error = "上游标记未完成（response.incomplete）"
		case typ == "response.failed" || obj.Get("status").String() == "failed":
			t.Error = "上游报告失败（response.failed）"
		default:
			t.Error = "上游返回错误（error）"
		}
	}
}

func responseBody(obj gjson.Result) string {
	if full := obj.Get("output_text"); full.Type == gjson.String && strings.TrimSpace(full.Str) != "" {
		return full.Str
	}
	var text strings.Builder
	for _, item := range obj.Get("output").Array() {
		appendMessageText(&text, item)
	}
	return text.String()
}

func appendMessageText(text *strings.Builder, item gjson.Result) {
	if kind := item.Get("type").String(); kind != "" && kind != "message" {
		return
	}
	for _, part := range item.Get("content").Array() {
		if kind := part.Get("type").String(); kind == "" || kind == "output_text" || kind == "text" {
			text.WriteString(part.Get("text").String())
		}
	}
}

// Codex can omit or mislabel Content-Type. Inspect just the first field so
// streaming probes still measure first output without waiting for EOF.
func oauthProbeStream(r *bufio.Reader) (bool, string) {
	for {
		b, err := r.ReadByte()
		if err == io.EOF {
			return false, "上游返回空响应"
		}
		if err != nil {
			return false, "读取上游响应失败"
		}
		if b == ' ' || b == '\r' || b == '\n' || b == '\t' {
			continue
		}
		_ = r.UnreadByte()
		if b == '{' {
			return false, ""
		}
		for _, field := range []string{":", "data:", "event:", "id:", "retry:"} {
			if b == field[0] {
				prefix, _ := r.Peek(len(field))
				if string(prefix) == field {
					return true, ""
				}
			}
		}
		return false, "上游响应格式无法识别"
	}
}

func (in Input) call(ctx context.Context, messages []message, session string, limit int) (t Turn, answer string) {
	defer func() {
		if t.Error != "" && t.Owner == "" {
			t.Owner = "unknown"
		}
	}()
	p := in.Job.Plan
	model := in.model()
	t.Read = -1
	body := map[string]any{"model": model, "stream": true}
	path := "/responses"
	if p.Protocol == "chat" {
		path = "/chat/completions"
		body["messages"] = messages
		body["stream_options"] = map[string]bool{"include_usage": true}
		if limit > 0 {
			body["max_completion_tokens"] = limit
		}
		if p.Effort != "" {
			body["reasoning_effort"] = p.Effort
		}
	} else {
		body["input"] = messages
		body["store"] = false
		if limit > 0 {
			body["max_output_tokens"] = limit
		}
		body["prompt_cache_key"] = session
		if p.Effort != "" {
			body["reasoning"] = map[string]string{"effort": p.Effort}
		}
	}
	started := time.Now()
	elapsed := func() int { return max(1, int(time.Since(started).Milliseconds())) }
	var resp *http.Response
	var err error
	if in.Responses != nil {
		run, cancel := context.WithTimeout(ctx, 150*time.Second)
		defer cancel()
		input := make([]any, 0, len(messages))
		for _, m := range messages {
			input = append(input, map[string]any{"role": m.Role, "content": m.Content})
		}
		body["input"] = input
		resp, err = in.Responses(run, body, session)
	} else {
		base := strings.TrimRight(in.URL, "/")
		if !strings.HasSuffix(base, "/v1") {
			base += "/v1"
		}
		b, _ := json.Marshal(body)
		req, e := http.NewRequestWithContext(ctx, "POST", base+path, bytes.NewReader(b))
		if e != nil {
			t.Error = "地址无效"
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream, application/json")
		req.Header.Set("Authorization", "Bearer "+in.Key)
		req.Header.Set("session_id", session)
		resp, err = Client.Do(req)
	}
	if err != nil {
		t.Error = "连接失败或超时"
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 65536))
		kind := gjson.GetBytes(data, "error.code").String()
		if kind == "" {
			kind = gjson.GetBytes(data, "error.type").String()
		}
		t.Owner = Cause("provider", "upstream", kind, resp.StatusCode, false, false)
		t.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		t.transient = t.Owner == "provider" && (resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 504)
		return
	}
	reader := io.LimitReader(resp.Body, 8<<20)
	stream := strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "event-stream")
	if in.Responses != nil {
		buffered := bufio.NewReader(reader)
		stream, t.Error = oauthProbeStream(buffered)
		if t.Error != "" {
			t.Duration = elapsed()
			return
		}
		reader = buffered
	}
	var text, items strings.Builder
	done := false
	var event string
	parse := func(raw string) {
		if raw == "[DONE]" {
			done = true
			return
		}
		if in.Responses != nil && stream && raw != "" && !gjson.Valid(raw) {
			t.Error = "上游流式响应格式异常"
			return
		}
		ev := gjson.Parse(raw)
		typ := ev.Get("type").String()
		if typ == "" {
			typ = event
		}
		obj := ev
		if ev.Get("response").IsObject() {
			obj = ev.Get("response")
		}
		if u := obj.Get("usage"); u.IsObject() {
			t.readUsage(u)
		}
		status := obj.Get("status").String()
		finish := ev.Get("choices.0.finish_reason").String()
		completed := typ == "response.completed" || typ == "response.done"
		switch {
		case typ == "response.cancelled" || typ == "response.canceled" || status == "cancelled" || status == "canceled":
			t.Error = "上游已取消响应"
			return
		case typ == "error" || typ == "response.failed" || typ == "response.incomplete",
			status == "failed" || status == "incomplete",
			ev.Get("error").IsObject() || obj.Get("error").IsObject():
			t.responseFailure(ev, obj, typ)
			return
		case typ == "response.refusal.delta" || finish == "content_filter":
			t.Error = "上游拒绝输出"
			return
		case finish == "length":
			t.Error = "回答被截断"
			return
		case completed || finish == "stop":
			done = true
		}
		delta := ev.Get("choices.0.delta.content").String()
		if typ == "response.output_text.delta" {
			delta = ev.Get("delta").String()
		}
		if stream && typ == "response.output_text.done" && text.Len() == 0 {
			delta = ev.Get("text").String()
		}
		if stream && typ == "response.output_item.done" && text.Len() == 0 {
			appendMessageText(&items, ev.Get("item"))
		}
		if stream && completed {
			if full := responseBody(obj); full != "" {
				text.Reset()
				delta = full
			} else if text.Len() == 0 {
				delta = items.String()
			}
		}
		if !stream {
			delta = obj.Get("choices.0.message.content").String()
			if delta == "" {
				delta = responseBody(obj)
			}
			done = delta != ""
		}
		if stream && t.First == 0 && (delta != "" || strings.Contains(typ, "reasoning") && strings.HasSuffix(typ, "delta") || ev.Get("choices.0.delta.reasoning_content").String() != "") {
			t.First = elapsed()
		}
		if delta != "" {
			if stream && t.Visible == 0 {
				t.Visible = elapsed()
			}
			text.WriteString(delta)
		}
	}
	if stream {
		sc := bufio.NewScanner(reader)
		sc.Buffer(make([]byte, 65536), 8<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				event = ""
			} else if strings.HasPrefix(line, "event:") {
				event = strings.TrimSpace(line[6:])
			} else if strings.HasPrefix(line, "data:") {
				parse(strings.TrimSpace(line[5:]))
			}
			if t.Error != "" || line == "data: [DONE]" || (done && p.Protocol != "chat") {
				break
			}
		}
		if sc.Err() != nil && t.Error == "" && !done {
			t.Error, t.transient = "流式连接中断", true
		}
	} else {
		raw, readErr := io.ReadAll(reader)
		switch {
		case readErr != nil:
			t.Error = "读取上游响应失败"
		case !gjson.ValidBytes(raw):
			t.Error = "上游响应格式无法识别"
		default:
			parse(string(raw))
		}
	}
	t.Duration = elapsed()
	answer = text.String()
	if t.Error == "" && (!done || strings.TrimSpace(answer) == "") {
		t.Error = "上游未返回可见正文"
		if stream && !done {
			t.Error, t.transient = "流式响应缺少结束标记", text.Len() > 0
		}
	}
	if c, e := codec(); e == nil {
		t.TextTokens, _ = c.Count(answer)
	}
	if t.Visible > 0 && t.Duration > t.Visible {
		t.Rate = float64(t.TextTokens) * 1000 / float64(t.Duration-t.Visible)
	}
	return
}

func (t *Turn) readUsage(u gjson.Result) {
	a, b := "input_tokens", "output_tokens"
	if u.Get("prompt_tokens").Exists() {
		a, b = "prompt_tokens", "completion_tokens"
	}
	t.Input = int(u.Get(a).Int())
	t.Output = int(u.Get(b).Int())
	t.HasUsage = u.Get(a).Exists() && u.Get(b).Exists()
	t.Reasoning = int(u.Get(b + "_details.reasoning_tokens").Int())
	if c := u.Get(a + "_details.cached_tokens"); c.Exists() && c.Type == gjson.Number {
		t.Read = int(c.Int())
	}
}

func (r *Result) charge(t Turn, p Plan) {
	r.Calls++
	r.Input += t.Input
	r.Output += t.Output
	r.Read += max(0, t.Read)
	if !t.HasUsage || p.Prices[0] == 0 || p.Prices[2] == 0 {
		r.Unpriced = true
	}
	r.Cost += (float64(max(0, t.Input-max(0, t.Read)))*p.Prices[0] + float64(max(0, t.Read))*p.Prices[1] + float64(t.Output)*p.Prices[2]) / 1e6
}

func Probe(ctx context.Context, in Input) (r Result) {
	j := in.Job
	p := j.Plan
	r = Result{Target: j.Target, ID: j.ID, Revision: j.Revision, Scheme: p.Scheme, Data: map[string]float64{}, Candy: "off"}
	defer func() { r.At = time.Now().Unix() }()
	if CheckURL(in.URL) != nil || strings.TrimSpace(in.Key) == "" {
		r.Error = "地址或密钥无效"
		return
	}
	if p.Candy != "off" {
		r.checkCandy(ctx, in)
		if r.Error != "" || (r.Candy == "wrong" && p.Candy == "exclude") {
			return
		}
	}
	r.conversation(ctx, in)
	if p.Dubias && r.Error == "" {
		in.RetryDubias = false // Scoring and admission reserve exactly three fingerprint calls.
		r.detectDubias(ctx, in)
	}
	return
}

func (r *Result) conversation(ctx context.Context, in Input) {
	p := in.Job.Plan
	session := uuid.NewString()
	prefix := session + "\n" + strings.Repeat(" sample", p.Tokens-64)
	messages := []message{{"user", prefix + "\n请用约一百个汉字概述降雨的过程。"}}
	var first []int
	var speed, inflate float64
	var ns, ni, success, duration int
	for i := 0; i < p.Rounds; i++ {
		if i > 0 {
			delay := p.Delay
			if i == p.Rounds-1 && i > 1 {
				delay = p.Hold
			}
			select {
			case <-ctx.Done():
				r.Error = "检测已停止"
				return
			case <-time.After(time.Duration(delay) * time.Second):
			}
		}
		t, a := in.call(ctx, messages, session, 2048)
		r.charge(t, p)
		r.Turns = append(r.Turns, t)
		if t.Error != "" {
			r.Owner = t.Owner
			r.Error = t.Error
			break
		}
		success++
		duration += t.Duration
		if t.First > 0 {
			first = append(first, t.First)
		}
		if t.Rate > 0 {
			ns++
			speed += t.Rate
		}
		if t.Output > t.Reasoning && t.TextTokens > 0 {
			inflate += float64(t.Output-t.Reasoning) / float64(t.TextTokens)
			ni++
		}
		messages = append(messages, message{"assistant", a}, message{"user", fmt.Sprintf("在原回答基础上再补充约一百个汉字，举第 %d 个例子。", i+1)})
	}
	if success > 0 && duration > 0 {
		r.Data["duration"] = float64(duration) / float64(success)
	}
	attempts := success
	for _, t := range r.Turns {
		if t.Owner == "provider" {
			attempts++
		}
	}
	if attempts > 0 {
		r.Data["success"] = 100 * float64(success) / float64(attempts)
	}
	if len(first) > 0 {
		sort.Ints(first)
		r.Data["first"] = float64(first[(len(first)-1)/2]+first[len(first)/2]) / 2
		r.Data["tail"] = float64(first[len(first)-1])
	}
	r.measureVariation(p.Rounds)
	if ns > 0 {
		r.Data["speed"] = speed / float64(ns)
	}
	if ni > 0 {
		r.Data["inflation"] = inflate / float64(ni)
	}
}

func (r *Result) checkCandy(ctx context.Context, in Input) {
	p := in.Job.Plan
	r.Candy = "unknown"
	if strings.TrimSpace(in.Prompt) == "" || strings.TrimSpace(in.Answer) == "" {
		r.Error = "请先配置糖果题目和答案"
		return
	}
	t, answer := in.call(ctx, []message{{"user", in.Prompt}}, uuid.NewString(), 8192)
	r.charge(t, p)
	if t.Error != "" {
		r.Owner = t.Owner
		r.Error = t.Error
		if t.Owner == "provider" {
			r.Data["success"] = 0
		}
		return
	}
	r.Candy = iqdetectd.CandyVerdict(answer, in.Answer)
	switch r.Candy {
	case "pass":
		r.Data["candy"] = 100
	case "wrong":
		r.Data["candy"] = 0
	default:
		r.Error = "无法识别糖果答案"
		return
	}
}

// Report a wrong answer immediately, without waiting for the fingerprint calls.
func MonitorProbe(ctx context.Context, in Input, wrong func(Result)) (r Result) {
	r = Result{Target: in.Job.Target, ID: in.Job.ID, Data: map[string]float64{}, Candy: "unknown"}
	defer func() { r.At = time.Now().Unix() }()
	if in.Responses == nil && (CheckURL(in.URL) != nil || strings.TrimSpace(in.Key) == "") {
		r.Error = "地址或密钥无效"
		return
	}
	r.checkCandy(ctx, in)
	if r.Candy == "wrong" {
		r.At = time.Now().Unix()
		wrong(r)
	}
	if ctx.Err() != nil {
		return
	}
	r.detectDubias(ctx, in)
	if MonitorPassed(r) {
		r.conversation(ctx, in)
	}
	return
}
