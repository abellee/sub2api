package qualityd

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Trial exists only while the account is under closer observation.
type Trial struct {
	Passes int
	Since  int64
	Note   string
}

var requiredChecks = []string{"cache", "first", "duration", "success", "reuse", "inflation", "keep", "speed", "dubias", "candy"}

func (p Plan) fullCheck() Plan {
	p.Dubias = true
	p.Candy = "score" // Even a wrong answer should leave a complete report.
	p.Rounds = max(3, p.Rounds)
	if p.Hold == 0 {
		p.Hold = 120
	}
	return p
}

func (r Result) failedCheck(p Plan) string {
	if r.Error != "" {
		return r.Error
	}
	if len(r.Turns) != p.Rounds || r.ReuseSamples != p.Rounds-1 {
		return "检测轮次或缓存数据不完整"
	}
	for _, k := range requiredChecks {
		if _, ok := r.Data[k]; !ok {
			if k == "dubias" && r.Dubias != nil {
				return "Dubias 指纹缺少数据，" + r.Dubias.Status
			}
			return gateNames[k] + "缺少数据"
		}
	}
	for _, turn := range r.Turns {
		if turn.Error != "" || turn.First <= 0 || turn.Duration <= 0 || turn.Rate <= 0 || turn.TextTokens <= 0 || turn.Output <= turn.Reasoning {
			return "首字、耗时、速度或用量样本不完整"
		}
	}
	if r.Candy != "pass" {
		return "糖果题未通过"
	}
	if r.Dubias == nil || r.Dubias.Used != dubiasCount || r.Data["dubias"] != 100 {
		return "Dubias 指纹与目标模型不匹配"
	}
	if r.Excluded {
		return gateNames[r.Reason] + "未通过"
	}
	if !r.Known || r.Score < p.Pass {
		return fmt.Sprintf("未达到 %.1f 分", p.Pass)
	}
	return ""
}

func (row *Row) advanceTrial(p Plan, r Result) {
	t := row.Trial
	t.Note = r.failedCheck(p)
	if t.Note == "" && (row.Evidence.Alert || row.Evidence.Fault) {
		t.Note = "本组真实请求表现未达标"
	}
	if t.Note != "" {
		t.Passes = 0
	} else {
		t.Passes++
	}
	if t.Passes >= p.TrialPasses {
		row.Trial = nil
		row.Interval = p.Min
		row.Next = r.At + int64(p.Min)*60
		return
	}
	row.Next = r.At + int64(p.TrialMinutes)*60
}

// Both scheduled and admission probes reserve against the same daily limits.
func (s *Server) reserveJob(tx storage, j Job, now int64) (lease, string, error) {
	p := j.Plan
	calls, cost := p.reserve(32768)
	day := Day(now)
	k := day + "/" + p.Key()
	var v spend
	if err := fetch(tx, "spend", k, &v); err != nil {
		return lease{}, "", err
	}
	if calls <= 0 || calls > p.DailyLimit-v.Calls {
		return lease{}, "今日剩余调用次数不足", nil
	}
	if p.Budget > 0 && v.Cost+cost > p.Budget {
		return lease{}, "今日预算不足", nil
	}
	v.Calls += calls
	v.Cost += cost
	return lease{Scheme: s.cfg.Scheme(p.Scheme), Job: j, Until: now + 3600, Day: day, Calls: calls, Cost: cost}, "", put(tx, "spend", k, now, v)
}

func (l lease) settle(tx storage, r Result) error {
	var v spend
	k := l.Day + "/" + l.Job.Plan.Key()
	if err := fetch(tx, "spend", k, &v); err != nil {
		return err
	}
	v.Calls += r.Calls - l.Calls
	if !r.Unpriced || r.Calls == 0 {
		v.Cost = max(0., v.Cost+r.Cost-l.Cost)
	}
	return put(tx, "spend", k, r.At, v)
}

type Admission struct {
	Target
	Revision int64
}

type PendingEnrollment struct {
	ID string
	At int64
}

type Enrollment struct {
	ID      string
	Account int64
}

func (s *Server) startAdmission(a Admission) (Job, error) {
	p, ok := s.cfg.Find(a.Key())
	if !ok || !p.Enabled || p.PassiveOnly || a.Revision != s.cfg.Revision || a.Account != 0 || s.Origin != "" {
		return Job{}, errors.New("请选择已启用的主动检测计划，配置变更后请刷新")
	}
	for _, k := range requiredChecks {
		if slices.Contains(s.cfg.Scheme(p.Scheme).Disabled, k) {
			return Job{}, errors.New("请在评分方案启用" + gateNames[k])
		}
	}
	now := time.Now().Unix()
	j := Job{Target: a.Target, Plan: p.fullCheck(), ID: uuid.NewString(), Revision: a.Revision}
	tx, err := s.db.Begin()
	if err != nil {
		return Job{}, err
	}
	defer func() { _ = tx.Rollback() }()
	l, note, err := s.reserveJob(tx, j, now)
	if err != nil {
		return Job{}, err
	}
	if note != "" {
		return Job{}, errors.New(note)
	}
	if err = put(tx, "admission", j.ID, now, l); err != nil {
		return Job{}, err
	}
	r := Result{Target: j.Target, ID: j.ID, Revision: j.Revision, At: now, Scheme: p.Scheme, Admission: "checking"}
	if err = put(tx, "result", j.ID, now, r); err != nil {
		return Job{}, err
	}
	return j, tx.Commit()
}

func (s *Server) checkAdmission(r Result) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var l lease
	if err = fetch(tx, "admission", r.ID, &l); err != nil {
		return false, err
	}
	if l.Job.ID == "" || l.Job.Target != r.Target {
		return false, errors.New("无效或重复的入组检测")
	}
	p := l.Job.Plan
	r.Grade = l.Scheme.Grade(p, r.Data)
	r.AdmissionNote = r.failedCheck(p)
	if current, ok := s.cfg.Find(p.Key()); !ok || !sameEvaluation(current.fullCheck(), p) || !reflect.DeepEqual(s.cfg.Scheme(p.Scheme), l.Scheme) {
		r.AdmissionNote = "计划已变更，请重新检测"
	}
	if err = l.settle(tx, r); err != nil {
		return false, err
	}
	if _, err = tx.Exec("DELETE FROM items WHERE kind='admission' AND k=?", r.ID); err != nil {
		return false, err
	}
	r.Admission = "rejected"
	if r.AdmissionNote == "" {
		r.Admission = "joining"
		if err = put(tx, "joining", r.ID, r.At, PendingEnrollment{ID: r.ID, At: r.At}); err != nil {
			return false, err
		}
	}
	if err = put(tx, "result", r.ID, r.At, r); err != nil {
		return false, err
	}
	return r.Admission == "joining", tx.Commit()
}

// A gateway restart after the account commit can replay this acknowledgment.
func (s *Server) enrolled(a Enrollment) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var r Result
	if err = fetch(tx, "result", a.ID, &r); err != nil {
		return err
	}
	if r.Admission != "joining" {
		return nil
	}
	now := time.Now().Unix()
	cfg := s.cfg
	if a.Account <= 0 {
		r.Admission = "failed"
		r.AdmissionNote = "写入失败，请核对账号管理"
	} else {
		r.Account = a.Account
		r.Admission = "joined"
		cfg.Plans = slices.Clone(cfg.Plans)
		for i, p := range cfg.Plans {
			if p.Key() != r.Key() {
				continue
			}
			if len(p.Accounts) > 0 && !slices.Contains(p.Accounts, a.Account) {
				cfg.Plans[i].Accounts = append(slices.Clone(p.Accounts), a.Account)
				cfg.Revision++
				if err = put(tx, "config", "current", now, cfg); err != nil {
					return err
				}
			}
			row := Row{Target: r.Target, Trial: &Trial{Since: now}, Last: &r, Next: now + int64(p.TrialMinutes)*60, Inactive: true}
			if err = put(tx, "row", r.IDKey(), now, row); err != nil {
				return err
			}
			break
		}
	}
	if err = put(tx, "result", r.ID, r.At, r); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM items WHERE kind='joining' AND k=?", r.ID); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.cfg = cfg
	}
	return err
}

func sameEvaluation(a, b Plan) bool {
	a.Accounts, b.Accounts = nil, nil
	a.Route, b.Route = false, false
	a.Routing, b.Routing = nil, nil
	a.Boost, b.Boost = 0, 0
	return reflect.DeepEqual(a, b)
}
