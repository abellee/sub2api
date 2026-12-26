package qualityd

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"log/slog"
	"math"
	_ "modernc.org/sqlite"
	"reflect"
	"slices"
	"sort"
	"sync"
	"time"
)

// A single owner serializes plan changes, work reservations and completions.
type Server struct {
	mu            sync.Mutex
	db            *sql.DB
	cfg           Config
	routing       RoutingDecisions
	Token, Origin string
	slots         chan struct{}
	synced        int64
	runs          map[string]bool
	losses        map[int64]lossCheck
	ctx           context.Context
}
type lease struct {
	Scheme Scheme
	Job    Job
	Until  int64
	Day    string
	Calls  int
	Cost   float64
}
type spend struct {
	Calls int
	Cost  float64
}

func Open(ctx context.Context, path, token, origin string) (*Server, error) {
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec("PRAGMA journal_mode=WAL;CREATE TABLE IF NOT EXISTS items(kind TEXT,k TEXT,at INTEGER,body TEXT NOT NULL,PRIMARY KEY(kind,k));CREATE INDEX IF NOT EXISTS item_time ON items(kind,at)")
	if e != nil {
		db.Close()
		return nil, e
	}
	s := &Server{db: db, Token: token, Origin: origin, slots: make(chan struct{}, 3), runs: map[string]bool{}, ctx: ctx}
	if e = fetch(db, "config", "current", &s.cfg); e != nil {
		db.Close()
		return nil, e
	}
	if s.cfg.Schemes == nil {
		s.cfg = Defaults()
	} else {
		s.cfg.upgradeSchemes()
	}
	s.cfg.fillMix()
	// Older versions could leave disabled or removed groups on disk until the next sync.
	if e = s.cfg.pruneMonitors(db, time.Now().Unix()); e != nil {
		_ = db.Close()
		return nil, e
	}
	if e = fetch(db, "routing", "current", &s.routing); e != nil {
		_ = db.Close()
		return nil, e
	}
	return s, nil
}
func (s *Server) Close() error { return s.db.Close() }

type storage interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func put(db storage, kind, k string, at int64, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	_, e = db.Exec("INSERT OR REPLACE INTO items VALUES(?,?,?,?)", kind, k, at, string(b))
	return e
}
func fetch(db storage, kind, k string, v any) error {
	var b []byte
	e := db.QueryRow("SELECT body FROM items WHERE kind=? AND k=?", kind, k).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func list[T any](db storage, kind string, from, to int64, limit int) ([]T, error) {
	rows, e := db.Query("SELECT body FROM items WHERE kind=? AND at>=? AND at<? ORDER BY at DESC LIMIT ?", kind, from, to, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var b []byte
		var v T
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func all[T any](db storage, kind string, n int) ([]T, error) {
	return list[T](db, kind, 0, math.MaxInt64, n)
}
func (s *Server) save(c Config) error {
	if c.Revision != s.cfg.Revision {
		return errors.New("配置已更新，请刷新页面")
	}
	c.fillMix()
	if err := c.Validate(); err != nil {
		return err
	}
	c.Revision++
	routing := c.retainRouting(s.cfg, s.routing)
	now := time.Now().Unix()
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer func() { _ = tx.Rollback() }()
	rows, e := all[Row](tx, "row", -1)
	if e != nil {
		return e
	}
	for _, r := range rows {
		p, ok := c.Find(r.Key())
		if !ok || len(p.Accounts) > 0 && !slices.Contains(p.Accounts, r.Account) {
			if _, e = tx.Exec("DELETE FROM items WHERE kind='row' AND k=?", r.IDKey()); e != nil {
				return e
			}
			continue
		}
		old, _ := s.cfg.Find(p.Key())
		if !sameEvaluation(old, p) || !reflect.DeepEqual(s.cfg.Scheme(old.Scheme), c.Scheme(p.Scheme)) {
			r.Hits = 0
			if r.Trial != nil {
				r.Trial.Passes = 0
				r.Trial.Note = ""
			}
			r.Interval = p.Min
			r.WindowStart, r.Next, r.Reference = 0, now, nil
		}
		refresh(&r, p, c)
		r.Routed = c.routes(p, routing) && !r.Inactive
		if e = put(tx, "row", r.IDKey(), now, r); e != nil {
			return e
		}
	}
	if e = put(tx, "routing", "current", now, routing); e != nil {
		return e
	}
	if e = s.commitConfig(tx, c, now); e != nil {
		return e
	}
	s.routing = routing
	return nil
}

func (s *Server) commitConfig(tx *sql.Tx, c Config, now int64) error {
	if !slices.Equal(c.Monitors, s.cfg.Monitors) {
		if err := c.pruneMonitors(tx, now); err != nil {
			return err
		}
	}
	if err := put(tx, "config", "current", now, c); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.cfg = c
	for group := range s.losses {
		if !c.monitorsGroup(group) {
			delete(s.losses, group)
		}
	}
	return nil
}
func refresh(r *Row, p Plan, c Config) {
	p.PassiveOnly = p.PassiveOnly || r.ObserveOnly
	if r.Trial != nil && !p.PassiveOnly {
		p = p.fullCheck()
	}
	r.PassiveOnly = p.PassiveOnly
	if p.PassiveOnly {
		r.Last = nil
		r.ActiveMetrics, r.ActiveSamples = nil, 0
		r.Next = 0
		r.Hits = 0
		r.Interval = 0
		r.Running = false
		if !r.Inactive {
			r.Notice = ""
		}
	}
	var last *Result
	if r.Last != nil && r.Last.Candy == "wrong" && p.Candy == "exclude" {
		last = r.Last
	}
	mixGrades(r, p, c.Scheme(p.Scheme), last)
}
func (p Plan) reserve(prompt int) (int, float64) {
	calls := p.Rounds
	rounds := float64(p.Rounds)
	in := rounds*float64(p.Tokens+256) + rounds*(rounds-1)*1100
	out := rounds * 2048
	if p.Dubias {
		calls += dubiasCount
		in += dubiasCount * dubiasInputBudget
		out += dubiasCount * dubiasOutputLimit
	}
	if p.Candy != "off" {
		calls++
		in += float64(prompt + 128)
		out += 8192
	}
	return calls, (in*p.Prices[0] + out*p.Prices[2]) / 1e6
}

// Discard the previous comparison only when it contributed to this row.
func (r *Row) retireFingerprint() {
	if r.Reference != nil {
		if _, old := r.Reference.Parts["fingerprint"]; old {
			r.Reference = nil
		}
	}
	if _, old := r.Parts["fingerprint"]; old {
		r.Grade = Grade{}
		r.ActiveKnown = false
	}
	if r.Trial != nil && r.Trial.Passes > 0 && r.Last != nil && r.Last.Dubias == nil {
		r.Trial.Passes = 0
		r.Trial.Note = "已更换为 Dubias，重新累计复测次数"
	}
}

func (s *Server) syncBatch(b Batch) (Update, error) {
	u := Update{}
	if b.Revision != s.cfg.Revision {
		return u, errors.New("配置已更新")
	}
	tx, e := s.db.Begin()
	if e != nil {
		return u, e
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()

	end := b.Collected
	if end <= 0 {
		end = now / 30 * 30
	}
	routing := s.cfg.routingDecisions(b, end, s.routing)
	observations, e := s.collect(tx, b, end)
	if e != nil {
		return u, e
	}
	old, e := all[Row](tx, "row", -1)
	if e != nil {
		return u, e
	}
	rows := map[string]Row{}
	for _, r := range old {
		rows[r.IDKey()] = r
	}
	leases, e := all[lease](tx, "lease", -1)
	if e != nil {
		return u, e
	}
	busy := map[int64]bool{}
	for _, l := range leases {
		if l.Until <= now+60 && slices.Contains(b.Running, l.Job.Point) {
			l.Until = now + 3600
			if e = put(tx, "lease", l.Job.IDKey(), now, l); e != nil {
				return u, e
			}
		}
		if l.Until > now {
			busy[l.Job.Account] = true
		}
	}
	passive := make(map[Point]bool, len(b.ObserveOnly))
	for _, point := range b.ObserveOnly {
		passive[point] = true
	}
	sort.SliceStable(b.Targets, func(i, j int) bool { return rows[b.Targets[i].IDKey()].Next < rows[b.Targets[j].IDKey()].Next })
	for _, t := range b.Targets {
		p, ok := s.cfg.Find(t.Key())
		if !ok || !p.Enabled || len(p.Accounts) > 0 && !slices.Contains(p.Accounts, t.Account) {
			continue
		}
		key := t.IDKey()
		r := rows[key]
		r.retireFingerprint()
		r.Target = t
		r.ObserveOnly = passive[t.Point]
		p.PassiveOnly = p.PassiveOnly || r.ObserveOnly
		if r.PassiveOnly != p.PassiveOnly {
			r.WindowStart = 0
		}
		if r.Notice == "今日预算不足" || r.Notice == "今日剩余调用次数不足" || r.Notice == "不在当前调度池" || r.Notice == "负载较高，推迟检测" {
			r.Notice = ""
		}
		if !p.PassiveOnly && r.Interval == 0 {
			r.Interval = p.Min
		}
		if r.Inactive || r.WindowStart == 0 {
			r.WindowStart, r.Reference = end, nil
		}
		r.Inactive = false
		r.Load = nil
		if l, ok := b.Loads[t.Account]; ok {
			r.Load = &l
		}
		if e = s.observeWindow(tx, &r, p, observations[t.Point], end, now); e != nil {
			return u, e
		}
		var l lease
		if e = fetch(tx, "lease", key, &l); e != nil {
			return u, e
		}
		r.Running = !p.PassiveOnly && l.Until > now
		if !p.PassiveOnly && !r.Running && r.Next <= now && r.Load.busy() {
			r.Next = now + 60
			r.Notice = "负载较高，推迟检测"
		} else if !p.PassiveOnly && !busy[t.Account] && r.Next <= now && len(u.Jobs) < min(4, b.Slots) {
			if r.Trial != nil {
				p = p.fullCheck()
			}
			j := Job{Target: t, ID: uuid.NewString(), Plan: p, Revision: b.Revision, Recovering: r.Last != nil && r.Last.Candy == "wrong" && p.Candy == "exclude"}
			reservation, note, err := s.reserveJob(tx, j, now)
			if err != nil {
				return u, err
			}
			r.Notice = note
			if note == "" {
				if e = put(tx, "lease", key, now, reservation); e != nil {
					return u, e
				}
				busy[t.Account] = true
				u.Jobs = append(u.Jobs, j)
				r.Running = true
			}
		}
		r.Routed = s.cfg.routes(p, routing)
		if ref := r.Reference; r.Routed && ref != nil && ref.Known && ref.Reliability > 0 {
			u.Ranks = append(u.Ranks, Rank{r.Point, ref.Score, p.Boost * ref.Reliability, false, now + 180})
		}
		delete(rows, key)
		if e = put(tx, "row", key, now, r); e != nil {
			return u, e
		}
	}
	if _, e = tx.Exec("DELETE FROM items WHERE kind='sample' AND at<?", now-86400); e != nil {
		return u, e
	}
	if _, e = tx.Exec("DELETE FROM items WHERE kind='active' AND at<?", now-86400); e != nil {
		return u, e
	}
	for key, r := range rows {
		if !r.Inactive || r.Routed {
			r.Inactive = true
			r.Running = false
			r.Load = nil
			r.Routed = false
			r.Notice = "不在当前调度池"
			if e = put(tx, "row", key, now, r); e != nil {
				return u, e
			}
		}
	}
	if len(routing) > 0 || len(s.routing) > 0 {
		if e = put(tx, "routing", "current", now, routing); e != nil {
			return u, e
		}
	}
	if e = tx.Commit(); e == nil {
		s.routing = routing
		s.synced = now
	}
	return u, e
}
func (s *Server) finish(r Result) (Result, error) {
	tx, e := s.db.Begin()
	if e != nil {
		return r, e
	}
	defer func() { _ = tx.Rollback() }()
	var l lease
	key := r.IDKey()
	if e = fetch(tx, "lease", key, &l); e != nil {
		return r, e
	}
	if l.Job.ID == "" || l.Job.ID != r.ID {
		return r, errors.New("过期或重复的检测结果")
	}
	p := l.Job.Plan
	var row Row
	if e = fetch(tx, "row", key, &row); e != nil {
		return r, e
	}
	r.Grade = s.cfg.Scheme(p.Scheme).Grade(p, r.Data)
	current, ok := s.cfg.Find(row.Key())
	if row.Trial != nil {
		current = current.fullCheck()
	}
	unchanged := l.Job.Revision == s.cfg.Revision || (sameEvaluation(current, p) && reflect.DeepEqual(l.Scheme, s.cfg.Scheme(p.Scheme)))
	if ok && unchanged && !row.Inactive && !row.PassiveOnly {
		row.Running = false
		row.Notice = ""
		row.Next = r.At
		if l.Job.Recovering && (r.Error != "" || r.Candy != "pass" || len(r.Turns) != p.Rounds) {
			row.Next = r.At + int64(p.Recovery*60)
			row.Notice = "等待恢复复检"
		} else if r.Error == "" || r.Owner == "provider" {
			row.Last = &r
			if len(r.Data) > 0 {
				if e = put(tx, "active", key+"/"+r.ID, max(r.At, row.WindowStart), r.Data); e != nil {
					return r, e
				}
			}
			if r.Candy == "wrong" && p.Candy == "exclude" {
				row.Next = r.At + int64(p.Recovery*60)
			}
		} else {
			row.Notice = r.Error
		}
		if row.Trial != nil {
			row.advanceTrial(p, r)
		}
		row.Next = max(row.Next, row.WindowStart)
		if e = put(tx, "row", key, r.At, row); e != nil {
			return r, e
		}
	}
	if _, e = tx.Exec("DELETE FROM items WHERE kind='lease' AND k=?", key); e != nil {
		return r, e
	}
	if e = l.settle(tx, r); e != nil {
		return r, e
	}
	if e = put(tx, "result", r.ID, r.At, r); e != nil {
		return r, e
	}
	return r, tx.Commit()
}
func (s *Server) Run() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := s.daily(time.Now().In(Zone)); err != nil {
			slog.Error("quality daily", "error", err)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Keep auxiliary traffic separate from group reports. Refresh the latest ten
// minutes so late requests and cancellations update the live score promptly.
func (s *Server) collect(tx *sql.Tx, b Batch, end int64) (map[Point][]Live, error) {
	if b.Collected > 0 {
		for _, t := range b.Targets {
			prefix := t.IDKey() + "/"
			if _, err := tx.Exec("DELETE FROM items WHERE kind IN ('live','reference') AND at>=? AND at<? AND k>=? AND k<?", b.Collected-600, b.Collected, prefix+fmt.Sprint(b.Collected-600), prefix+fmt.Sprint(b.Collected)); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec("DELETE FROM items WHERE kind='reference' AND at<?", end-86400); err != nil {
			return nil, err
		}
	}
	for kind, items := range map[string][]Live{"live": b.Live, "reference": b.References} {
		for _, v := range items {
			p, ok := s.cfg.Find(v.Key())
			if !ok || !p.Enabled || v.Account > 0 && len(p.Accounts) > 0 && !slices.Contains(p.Accounts, v.Account) {
				continue
			}
			key := fmt.Sprintf("%s/%d", v.IDKey(), v.Bucket)
			if kind == "reference" {
				key += fmt.Sprintf("/%d", v.Source)
			}
			if err := put(tx, kind, key, v.Bucket, v); err != nil {
				return nil, err
			}
		}
	}
	histories := map[Point][]Live{}
	rows, err := tx.Query("SELECT body FROM items WHERE kind IN ('live','reference') AND at>=? AND at<?", end-86400, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var v Live
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &v); err != nil {
			return nil, err
		}
		histories[v.Point] = append(histories[v.Point], v)
	}
	return histories, rows.Err()
}
