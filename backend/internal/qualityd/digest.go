package qualityd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tidwall/gjson"
	"io"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

type Advice struct {
	ID, Day, Text, Action, Status string
	Point
	Before, After *Grade
	Changed       int64
}
type Summary struct {
	RealGrade Grade
	Point
	Runs, Calls, Input, Read, Output, Unknown, Wrong int
	CandyCalls, Errors                               int
	Cost, Score, Standard                            float64
	Scored                                           int
	Real                                             Live
	Last                                             *Result
}
type Report struct {
	Day, AI, Delivery string
	Budget            float64
	Unlimited         int
	Entries           []Summary
	Advice            []Advice
	Total             Summary
}

func (a *Summary) add(v Live) {
	t := &a.Real
	t.Speed += v.Speed * float64(v.SpeedN)
	t.SpeedN += v.SpeedN
	t.Followups += v.Followups
	t.Limited += v.Limited
	t.Interrupted += v.Interrupted
	t.N += v.N
	t.Failures += v.Failures
	t.Client += v.Client
	t.Platform += v.Platform
	t.Unknown += v.Unknown
	t.Input += v.Input
	t.Read += v.Read
	t.Slow += v.Slow
	t.Retries += v.Retries
	t.First += v.First * float64(v.N)
	t.Tail += v.Tail * float64(v.N)
}
func (a *Summary) finish() {
	if a.Real.SpeedN > 0 {
		a.Real.Speed /= float64(a.Real.SpeedN)
	}
	if a.Real.N > 0 {
		a.Real.First /= float64(a.Real.N)
		a.Real.Tail /= float64(a.Real.N)
	}
	if a.Scored > 0 {
		a.Score /= float64(a.Scored)
		a.Standard /= float64(a.Scored)
	}
}
func (a *Summary) addResult(v Result, std Scheme) {
	a.Runs++
	if v.Candy != "off" && v.Candy != "" && v.Calls > 0 {
		a.CandyCalls++
	}
	if v.Error != "" {
		a.Errors++
	}
	a.Calls += v.Calls
	a.Cost += v.Cost
	a.Input += v.Input
	a.Read += v.Read
	a.Output += v.Output
	if v.Unpriced {
		a.Unknown++
	}
	if v.Candy == "wrong" {
		a.Wrong++
	}
	if v.Known {
		a.Score += v.Score
		a.Standard += std.Grade(Plan{Candy: "score"}, v.Data).Score
		a.Scored++
	}
}
func (s *Server) report(start time.Time) (Report, error) {
	d := s.cfg.Digest
	day := start.Format(time.DateOnly)
	r := Report{Day: day, Entries: []Summary{}, Advice: []Advice{}}
	// Snapshot the budget at report creation, independent of later plan edits.
	for _, plan := range s.cfg.Plans {
		if !plan.Enabled || len(d.Groups) > 0 && !slices.Contains(d.Groups, plan.Group) {
			continue
		}
		if plan.PassiveOnly {
			continue
		}
		if plan.Budget == 0 {
			r.Unlimited++
		} else {
			r.Budget += plan.Budget
		}
	}
	end := start.AddDate(0, 0, 1).Unix()
	from := start.Unix()
	samples, e := list[Result](s.db, "result", from, end, -1)
	if e != nil {
		return r, e
	}
	stats, e := list[Live](s.db, "live", from, end, -1)
	if e != nil {
		return r, e
	}
	var prev Report
	if e = fetch(s.db, "daily", start.AddDate(0, 0, -1).Format(time.DateOnly), &prev); e != nil {
		return r, e
	}
	past := map[Point]Summary{}
	for _, v := range prev.Entries {
		past[v.Point] = v
	}
	std := Defaults().Schemes[0]
	entries := map[Point]*Summary{}
	get := func(p Point) *Summary {
		if p.Account <= 0 || len(d.Groups) > 0 && !slices.Contains(d.Groups, p.Group) {
			return nil
		}
		if entries[p] == nil {
			entries[p] = &Summary{Point: p}
		}
		return entries[p]
	}
	for _, v := range samples {
		if a := get(v.Point); a != nil {
			a.addResult(v, std)
			r.Total.addResult(v, std)
			if a.Last == nil {
				copy := v
				copy.Turns = nil
				a.Last = &copy
			}
		}
	}
	daily := map[Point]*evidenceBand{}
	for _, v := range stats {
		if v.Account == 0 && (len(d.Groups) == 0 || slices.Contains(d.Groups, v.Group)) {
			r.Total.add(v)
		} else if a := get(v.Point); a != nil {
			a.add(v)
			if daily[v.Point] == nil {
				daily[v.Point] = &evidenceBand{}
			}
			daily[v.Point].add(v, 1)
			r.Total.add(v)
		}
	}
	r.Total.finish()
	var realMean weighted
	for _, a := range entries {
		a.finish()
		// Daily scores compare the group's own requests with a common rubric across plans.
		if b := daily[a.Point]; b != nil && b.same >= 5 {
			var h history
			h.bands[1] = *b
			a.RealGrade = std.Grade(Plan{}, h.summarize(end).Metrics)
			if a.RealGrade.Known {
				realMean.add(a.RealGrade.Score, 1)
			}
		}
		r.Entries = append(r.Entries, *a)
		old := past[a.Point]
		v := a.Real
		m := v.Data()
		suggest := func(action, text string) {
			g := Grade{Score: a.Score, Known: a.Scored > 0}
			if !g.Known {
				g = a.RealGrade
			}
			r.Advice = append(r.Advice, Advice{ID: day + "/" + a.IDKey() + "/" + action, Day: day, Point: a.Point, Text: text, Action: action, Status: "pending", Before: &g})
		}
		if a.Wrong > 0 {
			suggest("candy", fmt.Sprintf("糖果答错 %d 次，复核推理能力和排除策略。", a.Wrong))
		}
		if a.Last != nil {
			if fp, ok := a.Last.Data["fingerprint"]; ok && fp == 0 {
				suggest("fingerprint", "模型字段或多轮指纹有差异，核实模型映射。")
			}
			if len(a.Last.Similar) > 0 {
				suggest("source", fmt.Sprintf("与账号 %v 的指纹相似，核对上游独立性。", a.Last.Similar))
			}
			if a.Last.Data["inflation"] > 1.3 {
				suggest("inflation", fmt.Sprintf("输出用量约为本地计数的 %.2f 倍，复查分词与计价。", a.Last.Data["inflation"]))
			}
			if a.Last.Data["keep"] < d.LowCache && a.Last.Data["success"] > 0 {
				if _, ok := a.Last.Data["keep"]; ok {
					suggest("keep", "末轮缓存保持率偏低，安排同号长间隔复测。")
				}
			}
		}
		if v.Interrupted > 0 || v.Limited > 0 {
			suggest("provider", fmt.Sprintf("上游中断 %d 次，限流 %d 次。检查并发和可用额度。", v.Interrupted, v.Limited))
		}
		if v.N+v.Failures >= d.Minimum {
			if a.Scored >= 3 && a.Score >= 90 && m["success"] < d.LowSuccess {
				suggest("gap", fmt.Sprintf("主动均分 %.1f，真实成功率 %.1f%%，检查请求差异并降低新会话分流。", a.Score, m["success"]))
			}
			if v.N >= d.Minimum && (v.First > d.SlowMS || old.Real.N >= d.Minimum && v.First > old.Real.First*1.4) {
				suggest("slow", fmt.Sprintf("首字约 %.1f 秒，超过 30 秒 %d 次。减少新会话分流。", v.First/1000, v.Slow))
			}
			if m["success"] < d.LowSuccess {
				suggest("fail", fmt.Sprintf("记录到 %d 次上游错误，检查账号可用性。", v.Failures))
			}
			if v.N >= d.Minimum && v.Input > 0 && m["cache"] < d.LowCache {
				suggest("cache", fmt.Sprintf("缓存读取占比 %.1f%%，复测前缀并检查会话保持。", m["cache"]))
			}
		}
		if a.Scored >= 3 && a.Score >= 90 && v.N < d.Minimum {
			suggest("idle", "检测表现优秀但同组请求较少，查看跨组参考样本后再决定是否调整分流。")
		}
		if old.Scored > 0 && a.Scored > 0 && old.Standard-a.Standard >= 10 {
			suggest("decline", fmt.Sprintf("统一评分从 %.1f 降至 %.1f，复核首字和缓存变化。", old.Standard, a.Standard))
		}
		if old.Scored > 0 && a.Scored > 0 && a.Standard-old.Standard >= 10 {
			suggest("recovered", "统一评分提升至少 10 分，检查是否可以恢复流量。")
		}
		if a.Scored > 0 && a.Score < 70 && v.N >= d.Minimum {
			suggest("traffic", "评分低于 70 且仍在承接请求，复核分流比例。")
		}
	}
	r.Total.RealGrade = Grade{Known: realMean.n > 0, Score: roundScore(realMean.mean())}
	sort.Slice(r.Entries, func(i, j int) bool { return r.Entries[i].Standard > r.Entries[j].Standard })
	sort.Slice(r.Advice, func(i, j int) bool { return r.Advice[i].ID < r.Advice[j].ID })
	return r, nil
}
func postExternal(url, key string, body any) ([]byte, error) {
	if checkURL(url) != nil {
		return nil, errors.New("地址无效")
	}
	b, _ := json.Marshal(body)
	req, e := http.NewRequest("POST", url, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, e := Client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, errors.New("通知失败")
	}
	return io.ReadAll(io.LimitReader(res.Body, 65536))
}
func notify(r *Report, d Digest) {
	// Secrets stay in the service environment. A destination is an operator-provisioned alias.
	data := map[string]any{"date": r.Day, "summary": r.Total, "suggestions": r.Advice}
	b, _ := json.Marshal(data)
	if d.AI {
		r.AI = "未生成，请检查 AI 配置"
		if u := os.Getenv("QUALITY_AI_URL"); u != "" && d.AIModel != "" {
			body := map[string]any{"model": d.AIModel, "messages": []message{{"system", "用中文简要总结以下账号质量数据，只根据已有数字提出建议。"}, {"user", string(b)}}}
			if raw, e := postExternal(u, os.Getenv("QUALITY_AI_KEY"), body); e == nil {
				if v := gjson.GetBytes(raw, "choices.0.message.content").String(); v != "" {
					r.AI = v
				}
			}
		}
	}
	if d.Webhook != "" {
		var status []string
		for _, kind := range strings.Split(d.Webhook, ",") {
			switch kind {
			case "webhook", "telegram", "wecom", "email":
			default:
				continue
			}
			payload := any(data)
			msg := fmt.Sprintf("%s 账号质量日报\n检测 %d 次，均分 %.1f，糖果答错 %d 次，建议 %d 条。", r.Day, r.Total.Runs, r.Total.Score, r.Total.Wrong, len(r.Advice))
			if r.Total.RealGrade.Known {
				msg += fmt.Sprintf(" 真实均分 %.1f。", r.Total.RealGrade.Score)
			}
			if kind == "telegram" {
				payload = map[string]string{"chat_id": os.Getenv("QUALITY_TELEGRAM_CHAT"), "text": msg}
			} else if kind == "wecom" {
				payload = map[string]any{"msgtype": "text", "text": map[string]string{"content": msg}}
			}
			_, err := postExternal(os.Getenv("QUALITY_"+strings.ToUpper(kind)+"_URL"), "", payload)
			if err != nil {
				status = append(status, kind+" 未送达")
			} else {
				status = append(status, kind+" 已发送")
			}
		}
		r.Delivery = strings.Join(status, " · ")
	}
}
func (s *Server) cleanup(now time.Time, days int) error {
	_, err := s.db.Exec("DELETE FROM items WHERE kind IN ('result','daily','live','spend','action') AND at<?", now.AddDate(0, 0, -days-1).Unix())
	return err
}
func (s *Server) daily(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Digest
	if now.Hour() < d.Hour || now.Hour() == 0 && now.Minute() < 10 {
		return nil
	}
	if !d.Enabled {
		if now.Minute() == 0 && now.Hour() == d.Hour {
			return s.cleanup(now, d.Days)
		}
		return nil
	}
	start := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, Zone)
	var saved Report
	if err := fetch(s.db, "daily", start.Format(time.DateOnly), &saved); err != nil || saved.Day != "" {
		return err
	}
	r, err := s.report(start)
	if err != nil {
		return err
	}
	if err = put(s.db, "daily", r.Day, start.Unix(), r); err != nil {
		return err
	}
	if err = s.cleanup(now, d.Days); err != nil {
		return err
	}
	if d.AI || d.Webhook != "" {
		go func() {
			notify(&r, d)
			s.mu.Lock()
			defer s.mu.Unlock()
			_ = put(s.db, "daily", r.Day, start.Unix(), r)
		}()
	}
	return nil
}
