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
	Recommendation *Recommendation `json:",omitempty"`
	Before, After  *Grade
	Changed        int64
}
type Summary struct {
	activeCoverage weighted
	RealGrade      Grade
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
	if v.Variation != nil {
		if t.Variation == nil {
			t.Variation = &Variation{}
		}
		t.Variation.merge(v.Variation)
	}
	t.Duration += v.Duration * float64(v.DurationN)
	t.DurationN += v.DurationN
	t.Speed += v.Speed * float64(v.SpeedN)
	t.SpeedN += v.SpeedN
	t.Followups += v.Followups
	t.ReuseSamples += v.ReuseSamples
	t.ReuseSum += v.ReuseSum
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
	if a.Real.DurationN > 0 {
		a.Real.Duration /= float64(a.Real.DurationN)
	}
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
		a.activeCoverage.add(v.Coverage, 1)
		a.Score += v.Score
		a.Standard += std.Grade(Plan{Candy: "score", Dubias: true}, v.Data).Score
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
	rows, e := all[Row](s.db, "row", -1)
	if e != nil {
		return r, e
	}
	current := map[Point]bool{}
	for _, row := range rows {
		current[row.Point] = !row.Inactive
	}
	groups := choices{}
	sources := map[Point]string{}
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
		var metrics map[string]float64
		// Daily scores compare the group's own requests with a common rubric across plans.
		if b := daily[a.Point]; b != nil && b.same >= 5 {
			var h history
			h.bands[1] = *b
			h.exact.Real = a.Real
			metrics = h.summarize(end).Metrics
			a.RealGrade = std.realGrade(metrics)
			if a.RealGrade.Known {
				realMean.add(a.RealGrade.Score, 1)
			}
		}
		r.Entries = append(r.Entries, *a)
		p, ok := s.cfg.Find(a.Key())
		if !current[a.Point] || !ok || !p.Enabled {
			continue
		}
		// Compare the day's own traffic with the plan's rubric. Active results fill days without a real score.
		g := s.cfg.Scheme(p.Scheme).realGrade(metrics)
		source := "计划真实分"
		provisional := a.Real.N+a.Real.Failures < d.Minimum
		if !g.Known && !p.PassiveOnly && a.Scored > 0 {
			g = Grade{Known: true, Score: a.Score, Coverage: a.activeCoverage.mean()}
			source = "主动均分"
			provisional = false
		}
		if !p.PassiveOnly && a.Last != nil && a.Last.Excluded {
			g.Excluded, g.Reason = true, a.Last.Reason
		}
		warning := a.warning(d, p)
		rec := groups.add(a.Point, g, provisional || g.Coverage < .5, warning)
		sources[a.Point] = source
		if warning != "" && rec.Action != "backup" {
			rec.Basis += " · " + warning
		}
		r.Advice = append(r.Advice, Advice{ID: day + "/" + a.IDKey() + "/usage", Day: day, Point: a.Point, Status: "pending", Before: &g, Recommendation: rec})
	}
	groups.rank()
	for i := range r.Advice {
		a := &r.Advice[i]
		rec := a.Recommendation
		if a.Before.Known {
			rec.Basis = fmt.Sprintf("%s %.1f 分，%s", sources[a.Point], a.Before.Score, rec.Basis)
		}
		a.Action = rec.Action
		a.Text = rec.Label
		if rec.Priority > 0 {
			a.Text += fmt.Sprintf(" · 同组顺位 %d", rec.Priority)
		}
		a.Text += " · " + rec.Basis
	}
	r.Total.RealGrade = Grade{Known: realMean.n > 0, Score: roundScore(realMean.mean())}
	sort.Slice(r.Entries, func(i, j int) bool { return r.Entries[i].Standard > r.Entries[j].Standard })
	sort.Slice(r.Advice, func(i, j int) bool {
		a, b := r.Advice[i], r.Advice[j]
		if a.Key() != b.Key() {
			return a.Key() < b.Key()
		}
		x, y := a.Recommendation.Priority, b.Recommendation.Priority
		if x != y {
			return x > 0 && (y == 0 || x < y)
		}
		return a.Account < b.Account
	})
	return r, nil
}
func (a Summary) warning(d Digest, p Plan) string {
	v := a.Real
	m := v.Data()
	var warnings []string
	if v.N+v.Failures >= d.Minimum && m["success"] < d.LowSuccess {
		warnings = append(warnings, fmt.Sprintf("成功率 %.1f%%", m["success"]))
	}
	if v.N >= d.Minimum && v.First > d.SlowMS {
		warnings = append(warnings, fmt.Sprintf("首字 %.1f 秒", v.First/1000))
	}
	if v.N >= d.Minimum && v.Input > 0 && m["cache"] < d.LowCache {
		warnings = append(warnings, fmt.Sprintf("缓存读取 %.1f%%", m["cache"]))
	}
	if !p.PassiveOnly && a.Wrong > 0 && (p.Candy == "score" || p.Candy == "exclude") {
		warnings = append(warnings, fmt.Sprintf("糖果答错 %d 次", a.Wrong))
	}
	return strings.Join(warnings, "、")
}
func postExternal(url, key string, body any) ([]byte, error) {
	if CheckURL(url) != nil {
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
			body := map[string]any{"model": d.AIModel, "messages": []message{{"system", "用中文简述各分组、模型和接口下的账号质量、是否继续使用及使用顺序。仅引用已有数据和使用建议，保留样本不足的结论。不要建议修改请求内容、缓存或首字耗时，不要声称已改变调度。"}, {"user", string(b)}}}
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
			msg := fmt.Sprintf("%s 账号质量日报\n主动检测 %d 次，糖果答错 %d 次。", r.Day, r.Total.Runs, r.Total.Wrong)
			if r.Total.Scored > 0 {
				msg += fmt.Sprintf(" 主动均分 %.1f。", r.Total.Score)
			}
			counts := map[string]int{}
			for _, a := range r.Advice {
				counts[a.Recommendation.Label]++
			}
			for _, label := range []string{"优先使用", "继续使用", "仅作备用", "建议暂停", "继续观察"} {
				if counts[label] > 0 {
					msg += fmt.Sprintf(" %s %d 项。", label, counts[label])
				}
			}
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
