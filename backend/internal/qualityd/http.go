package qualityd

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const Prefix = "/api/v1/admin/quality/"

func (s *Server) admin(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	if s.Token != "" && subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+s.Token)) == 1 {
		return true
	}
	if s.Origin == "" || !strings.HasPrefix(auth, "Bearer ") || !strings.HasPrefix(r.URL.Path, Prefix) {
		return false
	}
	req, e := http.NewRequestWithContext(r.Context(), "GET", s.Origin+"/api/v1/auth/me", nil)
	if e != nil {
		return false
	}
	req.Header.Set("Authorization", auth)
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	role := gjson.GetBytes(b, "data.role").String()
	return res.StatusCode == 200 && (role == "admin" || role == "developer")
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/health" {
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		return
	}
	if !s.admin(r) {
		http.Error(w, "{}", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	v, e := s.dispatch(r)
	code := 0
	msg := "ok"
	if e != nil {
		code = 400
		msg = e.Error()
		w.WriteHeader(code)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": v})
}
func (s *Server) dispatch(r *http.Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	decode := func(v any) error { return json.NewDecoder(r.Body).Decode(v) }
	switch r.Method + " " + r.URL.Path {
	case "GET /internal/config":
		pending, err := all[PendingEnrollment](s.db, "joining", -1)
		return struct {
			Config
			Pending []PendingEnrollment
		}{s.cfg, pending}, err
	case "GET /internal/monitor-state":
		return s.monitorSnapshot()
	case "POST /internal/monitor-restore":
		var in MonitorRestore
		if err := decode(&in); err != nil {
			return nil, err
		}
		return s.restoreMonitor(in, now)
	case "POST /internal/monitors":
		var b MonitorBatch
		if err := decode(&b); err != nil {
			return nil, err
		}
		return s.syncMonitors(b, now)
	case "POST /internal/monitor-losses":
		var reports []LossReport
		if err := decode(&reports); err != nil {
			return nil, err
		}
		s.recordLosses(reports)
		return true, nil
	case "POST /internal/monitor-traffic":
		var batch TrafficBatch
		if err := decode(&batch); err != nil {
			return nil, err
		}
		return s.recordTraffic(batch, now)
	case "PUT " + Prefix + "monitor":
		var edit MonitorEdit
		if err := decode(&edit); err != nil {
			return nil, err
		}
		return s.saveMonitor(edit)
	case "POST /internal/monitor-result":
		var result MonitorResult
		if err := decode(&result); err != nil {
			return nil, err
		}
		return s.completeMonitor(result, now)
	case "POST /internal/admit":
		var a Admission
		if err := decode(&a); err != nil {
			return nil, err
		}
		return s.startAdmission(a)
	case "POST /internal/check":
		var result Result
		if err := decode(&result); err != nil {
			return nil, err
		}
		return s.checkAdmission(result)
	case "POST /internal/join":
		var a Enrollment
		if err := decode(&a); err != nil {
			return nil, err
		}
		return true, s.enrolled(a)
	case "POST /internal/sync":
		var b Batch
		if e := decode(&b); e != nil {
			return nil, e
		}
		return s.syncBatch(b)
	case "POST /internal/result":
		var v Result
		if e := decode(&v); e != nil {
			return nil, e
		}
		return s.finish(v)
	case "POST " + Prefix + "archive":
		var query struct{ Before string }
		if err := decode(&query); err != nil {
			return nil, err
		}
		until, err := time.ParseInLocation(time.DateOnly, query.Before, Zone)
		if err != nil {
			return nil, errors.New("请选择有效日期")
		}
		today := time.Now().In(Zone)
		start := time.Date(today.Year(), today.Month(), today.Day()-s.cfg.Digest.Days, 0, 0, 0, 0, Zone)
		return list[Report](s.db, "daily", start.Unix(), until.Unix(), 30)
	case "GET " + Prefix + "state":
		rows, e := all[Row](s.db, "row", -1)
		if e != nil {
			return nil, e
		}
		s.cfg.recommend(rows)
		results, e := all[Result](s.db, "result", 500)
		if e != nil {
			return nil, e
		}
		for i, r := range results {
			if r.Admission == "checking" && now-r.At > 3600 {
				results[i].AdmissionNote = "未收到检测结果，请核对后再试"
			}
		}
		days, e := all[Report](s.db, "daily", min(31, s.cfg.Digest.Days))
		if e != nil {
			return nil, e
		}
		actions, e := all[Advice](s.db, "action", -1)
		if e != nil {
			return nil, e
		}
		for i, a := range actions {
			if a.Status != "accepted" {
				continue
			}
			for _, d := range days {
				if d.Day <= Day(a.Changed) {
					continue
				}
				for _, v := range d.Entries {
					if v.Point == a.Point && (v.Scored > 0 || v.RealGrade.Known) {
						if v.Scored > 0 {
							actions[i].After = &Grade{Known: true, Score: v.Score}
						} else {
							actions[i].After = &v.RealGrade
						}
					}
				}
				if actions[i].After != nil {
					break
				}
			}
		}
		monitors, err := s.monitorView()
		if err != nil {
			return nil, err
		}
		return map[string]any{"Monitors": monitors, "Losses": s.lossReports(), "Config": s.cfg, "Routing": s.routing, "Defaults": Defaults(), "Plan": DefaultPlan(), "Rows": rows, "Results": results, "Reports": days, "Actions": actions, "Synced": s.synced, "Local": s.Origin != "", "Running": maps.Clone(s.runs)}, nil
	case "GET " + Prefix + "series", "GET " + Prefix + "measurements":
		group, err := strconv.ParseInt(r.URL.Query().Get("group"), 10, 64)
		if err != nil || group <= 0 {
			return nil, errors.New("请选择有效分组")
		}
		account, err := strconv.ParseInt(r.URL.Query().Get("account"), 10, 64)
		if err != nil || account <= 0 {
			return nil, errors.New("请选择有效账号")
		}
		p := Point{Group: group, Account: account, Model: r.URL.Query().Get("model"), Protocol: r.URL.Query().Get("protocol")}
		if p.Model == "" || !slices.Contains([]string{"responses", "chat"}, p.Protocol) {
			return nil, errors.New("请选择有效模型和接口")
		}
		if r.URL.Path == Prefix+"measurements" {
			minutes, err := strconv.Atoi(r.URL.Query().Get("minutes"))
			if err != nil || !slices.Contains([]int{30, 60, 1440}, minutes) {
				return nil, errors.New("请选择最近 30 分钟、1 小时或 24 小时")
			}
			return s.measurements(p, now/30*30, minutes)
		}
		return pointItems[Sample](s.db, "sample", p, now-3*60*60, now+1)
	case "PUT " + Prefix + "config", "POST " + Prefix + "preview":
		var c Config
		if e := decode(&c); e != nil {
			return nil, e
		}
		if r.Method == "PUT" {
			if e := s.save(c); e != nil {
				return nil, e
			}
			return s.cfg, nil
		}
		c.fillMix()
		if e := c.Validate(); e != nil {
			return nil, e
		}
		rows, e := all[Row](s.db, "row", -1)
		if e != nil {
			return nil, e
		}
		routing := c.retainRouting(s.cfg, s.routing)
		preview := []Row{}
		for _, row := range rows {
			if p, ok := c.Find(row.Key()); ok && (len(p.Accounts) == 0 || slices.Contains(p.Accounts, row.Account)) {
				refresh(&row, p, c)
				row.Routed = c.routes(p, routing) && !row.Inactive
				preview = append(preview, row)
			}
		}
		return preview, nil
	case "POST " + Prefix + "retest":
		var p Point
		if e := decode(&p); e != nil {
			return nil, e
		}
		var v Row
		if e := fetch(s.db, "row", p.IDKey(), &v); e != nil {
			return nil, e
		}
		p0, _ := s.cfg.Find(p.Key())
		if p0.PassiveOnly || v.ObserveOnly {
			return nil, errors.New("该计划仅根据真实流量评分，已关闭主动检测")
		}
		if v.Account == 0 || v.Inactive || v.Running || !p0.Enabled {
			return nil, errors.New("账号不存在或正在检测")
		}
		if v.WindowStart > now {
			v.WindowStart = now / 30 * 30
		}
		v.Next = now
		return true, put(s.db, "row", p.IDKey(), now, v)
	case "POST " + Prefix + "advice":
		var a Advice
		if e := decode(&a); e != nil {
			return nil, e
		}
		var d Report
		if e := fetch(s.db, "daily", a.Day, &d); e != nil {
			return nil, e
		}
		for _, item := range d.Advice {
			if item.ID == a.ID && (a.Status == "accepted" || a.Status == "ignored" || a.Status == "pending") {
				item.Status = a.Status
				item.Changed = now
				return true, put(s.db, "action", a.ID, now, item)
			}
		}
	case "POST " + Prefix + "instant":
		var in Input
		if e := decode(&in); e != nil {
			return nil, e
		}
		p := in.Job.Plan
		if p.PassiveOnly {
			return nil, errors.New("即时检测需要启用主动检测")
		}
		if e := p.Validate(); e != nil {
			return nil, e
		}
		scheme := s.cfg.Scheme(p.Scheme)
		if scheme.Name == "" {
			return nil, errors.New("评分方案不存在，请重新选择评分方案")
		}
		in.URL = strings.TrimSpace(in.URL)
		if err := CheckURL(in.URL); err != nil {
			return nil, err
		}
		in.Key = strings.TrimSpace(in.Key)
		if in.Key == "" {
			return nil, errors.New("请填写上游 API Key")
		}
		if p.Candy != "off" {
			if len(in.Prompt) > 32768 {
				return nil, errors.New("糖果题目超过 32768 字节，请在智商检测中缩短题目")
			}
			if strings.TrimSpace(in.Prompt) == "" || strings.TrimSpace(in.Answer) == "" {
				return nil, errors.New("请先在智商检测配置糖果题目及答案")
			}
		}
		select {
		case s.slots <- struct{}{}:
		default:
			return nil, errors.New("已有三项检测运行中")
		}
		id := uuid.NewString()
		in.Upstream = "" // Instant checks use the submitted plan model.
		in.Job = Job{ID: id, Plan: p, Revision: s.cfg.Revision, Target: Target{Point: Point{Model: p.Model, Protocol: p.Protocol, Group: p.Group}, Name: in.Job.Name}}
		s.runs[id] = true
		go func() {
			defer func() { <-s.slots }()
			v := Probe(s.ctx, in)
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.runs, id)
			v.Grade = scheme.Grade(p, v.Data)
			if err := put(s.db, "result", id, v.At, v); err != nil {
				s.runs[id] = false
			}
		}()
		return id, nil
	}
	return nil, errors.New("无效操作")
}
