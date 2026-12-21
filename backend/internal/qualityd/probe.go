package qualityd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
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
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Input only lives for the lifetime of a single run. Never serialize it in a result.
type Input struct {
	URL, Key, Prompt, Answer, Upstream string
	Job                                Job
}

var codec = sync.OnceValues(func() (tokenizer.Codec, error) { return tokenizer.Get(tokenizer.O200kBase) })

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("请使用不含密钥、查询参数的 HTTPS 地址")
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

func (in Input) call(ctx context.Context, messages []message, session string, limit int) (t Turn, answer string) {
	defer func() {
		if t.Error != "" && t.Owner == "" {
			t.Owner = "unknown"
		}
	}()
	p := in.Job.Plan
	model := in.Upstream
	if model == "" {
		model = p.Model
	}
	t.Read = -1
	body := map[string]any{"model": model, "stream": true}
	path := "/responses"
	if p.Protocol == "chat" {
		path = "/chat/completions"
		body["messages"] = messages
		body["stream_options"] = map[string]bool{"include_usage": true}
		body["max_completion_tokens"] = limit
		if p.Effort != "" {
			body["reasoning_effort"] = p.Effort
		}
	} else {
		body["input"] = messages
		body["max_output_tokens"] = limit
		body["prompt_cache_key"] = session
		if p.Effort != "" {
			body["reasoning"] = map[string]string{"effort": p.Effort}
		}
	}
	base := strings.TrimRight(in.URL, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", base+path, bytes.NewReader(b))
	if err != nil {
		t.Error = "地址无效"
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+in.Key)
	req.Header.Set("session_id", session)
	started := time.Now()
	elapsed := func() int { return max(1, int(time.Since(started).Milliseconds())) }
	resp, err := Client.Do(req)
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
		return
	}
	var text strings.Builder
	var sig []string
	var fingerprint string
	done := false
	stream := strings.Contains(resp.Header.Get("Content-Type"), "event-stream")
	for _, k := range []string{"openai-processing-ms", "x-request-id", "cf-ray", "x-ratelimit-limit-requests", "via"} {
		if resp.Header.Get(k) != "" {
			sig = append(sig, k)
		}
	}
	parse := func(raw string) {
		if raw == "[DONE]" {
			done = true
			return
		}
		ev := gjson.Parse(raw)
		typ := ev.Get("type").String()
		if typ == "error" || typ == "response.failed" || typ == "response.incomplete" || ev.Get("error.message").Exists() {
			kind := ev.Get("error.code").String()
			if kind == "" {
				kind = ev.Get("response.error.code").String()
			}
			if kind == "" {
				kind = ev.Get("code").String()
			}
			t.Owner = Cause("provider", "upstream", kind, 0, false, false)
			t.Error = "上游未完整返回"
			return
		}
		obj := ev
		if ev.Get("response").IsObject() {
			obj = ev.Get("response")
		}
		if typ == "response.completed" || ev.Get("choices.0.finish_reason").String() == "stop" {
			done = true
		}
		if ev.Get("choices.0.finish_reason").String() == "length" {
			t.Error = "回答被截断"
		}
		if m := obj.Get("model").String(); m != "" && len(m) < 160 && !strings.Contains(m, in.Key) {
			t.Actual = m
		}
		if fp := obj.Get("system_fingerprint").String(); fp != "" {
			fingerprint = fp
		}
		delta := ev.Get("choices.0.delta.content").String()
		if typ == "response.output_text.delta" {
			delta = ev.Get("delta").String()
		}
		if !stream {
			delta = obj.Get("choices.0.message.content").String()
			if delta == "" {
				delta = obj.Get("output.0.content.0.text").String()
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
		u := obj.Get("usage")
		if !u.IsObject() {
			return
		}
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
	reader := io.LimitReader(resp.Body, 8<<20)
	if stream {
		sc := bufio.NewScanner(reader)
		sc.Buffer(make([]byte, 65536), 8<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, "data:") {
				parse(strings.TrimSpace(line[5:]))
			}
			if t.Error != "" || line == "data: [DONE]" {
				break
			}
		}
		if sc.Err() != nil {
			t.Error = "流式连接中断"
		}
	} else {
		raw, _ := io.ReadAll(reader)
		parse(string(raw))
	}
	t.Duration = elapsed()
	answer = text.String()
	if t.Error == "" && (!done || strings.TrimSpace(answer) == "") {
		t.Error = "未收到完整正文"
	}
	if c, e := codec(); e == nil {
		t.TextTokens, _ = c.Count(answer)
	}
	if t.Visible > 0 && t.Duration > t.Visible {
		t.Rate = float64(t.TextTokens) * 1000 / float64(t.Duration-t.Visible)
	}
	if fingerprint != "" {
		t.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(fingerprint)))[:16]
	}
	t.Pattern = fmt.Sprintf("%s / SSE=%t / usage=%t / %s", p.Protocol, stream, t.HasUsage, strings.Join(sig, ","))
	return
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

// Measure the share of the previous prompt that could be reused. A cached
// continuation can exceed that prompt. A shortened input is not comparable.
func (r *Result) measureReuse(rounds int) {
	var sum float64
	for i := 1; i < len(r.Turns); i++ {
		prev, t := r.Turns[i-1], &r.Turns[i]
		if prev.Error != "" || t.Error != "" || prev.Input <= 0 || t.Input < prev.Input || t.Read < 0 || t.Read > t.Input {
			continue
		}
		rate := 100 * float64(min(t.Read, prev.Input)) / float64(prev.Input)
		t.Reuse = &rate
		if r.MinReuse == nil || rate < *r.MinReuse {
			r.MinReuse = t.Reuse
		}
		r.ReuseSamples++
		sum += rate
		if i == rounds-1 {
			r.Data["keep"] = rate
		}
	}
	if r.ReuseSamples > 0 {
		r.Data["cache"] = sum / float64(r.ReuseSamples)
	}
}

func Probe(ctx context.Context, in Input) (r Result) {
	j := in.Job
	p := j.Plan
	r = Result{Target: j.Target, ID: j.ID, Revision: j.Revision, Scheme: p.Scheme, Data: map[string]float64{}, Candy: "off"}
	defer func() { r.At = time.Now().Unix() }()
	if checkURL(in.URL) != nil || strings.TrimSpace(in.Key) == "" {
		r.Error = "地址或密钥无效"
		return
	}
	if p.Candy != "off" {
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
			if p.Candy == "exclude" {
				return
			}
		default:
			r.Error = "无法识别糖果答案"
			return
		}
	}
	session := uuid.NewString()
	prefix := session + "\n" + strings.Repeat(" sample", p.Tokens-64)
	messages := []message{{"user", prefix + "\n请用约一百个汉字概述降雨的过程。"}}
	var first []int
	var speed, inflate float64
	var ns, ni, success int
	var fp, pattern string
	fpSamples := 0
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
		expected := in.Upstream
		if expected == "" {
			expected = p.Model
		}
		if t.Actual != "" {
			if t.Fingerprint != "" {
				fpSamples++
			}
			if t.Actual != expected {
				r.Data["fingerprint"] = 0
			}
		}
		if fp != "" && t.Fingerprint != "" && fp != t.Fingerprint || pattern != "" && pattern != t.Pattern {
			r.Data["fingerprint"] = 0
		}
		if t.Fingerprint != "" {
			fp = t.Fingerprint
		}
		pattern = t.Pattern
		messages = append(messages, message{"assistant", a}, message{"user", fmt.Sprintf("在原回答基础上再补充约一百个汉字，举第 %d 个例子。", i+1)})
	}
	if p.Rounds > 1 && fpSamples == p.Rounds {
		if _, ok := r.Data["fingerprint"]; !ok {
			r.Data["fingerprint"] = 100
		}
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
	r.measureReuse(p.Rounds)
	if ns > 0 {
		r.Data["speed"] = speed / float64(ns)
	}
	if ni > 0 {
		r.Data["inflation"] = inflate / float64(ni)
	}
	return
}
func Matches(r Result, rows []Row) []int64 {
	var ids []int64
	for _, v := range rows {
		if v.Account == r.Account || v.Last == nil || v.Model != r.Model {
			continue
		}
		for _, t := range r.Turns {
			if t.Fingerprint != "" && slices.ContainsFunc(v.Last.Turns, func(a Turn) bool { return t.Fingerprint == a.Fingerprint && t.Pattern == a.Pattern }) {
				if !slices.Contains(ids, v.Account) {
					ids = append(ids, v.Account)
				}
				break
			}
		}
	}
	return ids
}
