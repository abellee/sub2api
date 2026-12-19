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
	Token, Origin string
	slots         chan struct{}
	synced        int64
	observed      int64
	runs          map[string]bool
	ctx           context.Context
}
type lease struct {
	Job   Job
	Until int64
	Day   string
	Calls int
	Cost  float64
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
	s := &Server{db: db, Token: token, Origin: origin, cfg: Defaults(), slots: make(chan struct{}, 3), runs: map[string]bool{}, ctx: ctx}
	if e = fetch(db, "config", "current", &s.cfg); e != nil {
		db.Close()
		return nil, e
	}
	s.cfg.fillMix()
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
	if err := c.Validate(); err != nil {
		return err
	}
	c.fillMix()
	c.Revision++
	now := time.Now().Unix()
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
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
		if !reflect.DeepEqual(old, p) || !reflect.DeepEqual(s.cfg.Scheme(old.Scheme), c.Scheme(p.Scheme)) {
			r.Hits = 0
			r.Interval = p.Min
			r.Next = min(r.Next, now+int64(60*p.Min))
			if p.Candy != "off" && old.Candy == "off" {
				r.Next = now
			}
		}
		refresh(&r, p, c)
		if e = put(tx, "row", r.IDKey(), now, r); e != nil {
			return e
		}
	}
	if e = put(tx, "config", "current", now, c); e != nil {
		return e
	}
	if e = tx.Commit(); e == nil {
		s.cfg = c
		s.observed = 0
	}
	return e
}
func refresh(r *Row, p Plan, c Config) {
	r.PassiveOnly = p.PassiveOnly
	if p.PassiveOnly {
		r.Last = nil
		r.Next = 0
		r.Hits = 0
		r.Interval = 0
		r.Running = false
		if !r.Inactive {
			r.Notice = ""
		}
	}
	last := r.Last
	if last != nil && time.Now().Unix()-last.At > int64(max(p.Max, p.Recovery)*120) && !(last.Candy == "wrong" && p.Candy == "exclude") {
		last = nil
	}
	mixGrades(r, p, c.Scheme(p.Scheme), last)
	r.Routed = p.Enabled && p.Route && !r.Inactive
}
func (p Plan) reserve(prompt int) (int, float64) {
	calls := p.Rounds
	in := p.Rounds*(p.Tokens+256) + p.Rounds*(p.Rounds-1)*1100
	out := p.Rounds * 2048
	if p.Candy != "off" {
		calls++
		in += prompt + 128
		out += 8192
	}
	return calls, (float64(in)*p.Prices[0] + float64(out)*p.Prices[2]) / 1e6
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
	defer tx.Rollback()
	now := time.Now().Unix()
	day := Day(now)

	end := now / 300 * 300
	var histories map[Point]*history
	if s.observed != end || b.Collected > 0 || len(b.Live)+len(b.References) > 0 {
		histories, e = s.collect(tx, b, end)
		if e != nil {
			return u, e
		}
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
		if l.Until > now {
			busy[l.Job.Account] = true
		}
	}
	sort.SliceStable(b.Targets, func(i, j int) bool { return rows[b.Targets[i].IDKey()].Next < rows[b.Targets[j].IDKey()].Next })
	for _, t := range b.Targets {
		p, ok := s.cfg.Find(t.Key())
		if !ok || !p.Enabled || len(p.Accounts) > 0 && !slices.Contains(p.Accounts, t.Account) {
			continue
		}
		key := t.IDKey()
		r := rows[key]
		r.Target = t
		if r.Notice == "今日预算不足" || r.Notice == "不在当前调度池" || r.Notice == "负载较高，推迟检测" {
			r.Notice = ""
		}
		if !p.PassiveOnly && r.Interval == 0 {
			r.Interval = p.Min
		}
		if r.Inactive && histories == nil {
			r.Evidence = Evidence{}
			r.Real = Live{}
		}
		r.Inactive = false
		r.Load = nil
		if l, ok := b.Loads[t.Account]; ok {
			r.Load = &l
		}
		if histories != nil {
			h := histories[t.Point]
			if h == nil {
				h = &history{}
			}
			h.exact.finish()
			r.Real = h.exact.Real
			r.Evidence = h.summarize(end)
			if !p.PassiveOnly && p.Adaptive && !r.Excluded && !r.Running && r.Last != nil && (r.Evidence.Alert || r.Evidence.Recent < 5 && r.Interval > p.Min) {
				r.Interval = p.Min
				r.Hits = 0
				r.Next = min(r.Next, r.Last.At+int64(p.Min*60))
			}
		}
		refresh(&r, p, s.cfg)
		var l lease
		if e = fetch(tx, "lease", key, &l); e != nil {
			return u, e
		}
		r.Running = !p.PassiveOnly && l.Until > now
		if !p.PassiveOnly && !r.Running && r.Next <= now && r.Load.busy() {
			r.Next = now + 60
			r.Notice = "负载较高，推迟检测"
		} else if !p.PassiveOnly && !busy[t.Account] && r.Next <= now && len(u.Jobs) < min(4, b.Slots) {
			calls, cost := p.reserve(32768)
			var v spend
			budgetKey := day + "/" + p.Key()
			if e = fetch(tx, "spend", budgetKey, &v); e != nil {
				return u, e
			}
			if v.Calls+calls > p.DailyLimit || p.Budget > 0 && v.Cost+cost > p.Budget {
				r.Notice = "今日预算不足"
			} else {
				v.Calls += calls
				v.Cost += cost
				j := Job{Target: t, ID: uuid.NewString(), Plan: p, Revision: b.Revision, Recovering: r.Last != nil && r.Last.Candy == "wrong" && p.Candy == "exclude"}
				if e = put(tx, "spend", budgetKey, now, v); e != nil {
					return u, e
				}
				if e = put(tx, "lease", key, now, lease{j, now + 3600, day, calls, cost}); e != nil {
					return u, e
				}
				busy[t.Account] = true
				u.Jobs = append(u.Jobs, j)
				r.Running = true
			}
		}
		if r.Routed && (r.Known || r.Excluded) {
			u.Ranks = append(u.Ranks, Rank{r.Point, r.Score, p.Boost, r.Excluded, now + 180})
		}
		delete(rows, key)
		if e = put(tx, "row", key, now, r); e != nil {
			return u, e
		}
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
	if e = tx.Commit(); e == nil {
		s.synced = now
		s.observed = end
	}
	return u, e
}
func (s *Server) finish(r Result) (Result, error) {
	tx, e := s.db.Begin()
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	var l lease
	key := r.IDKey()
	if e = fetch(tx, "lease", key, &l); e != nil {
		return r, e
	}
	if l.Job.ID == "" || l.Job.ID != r.ID {
		return r, errors.New("过期或重复的检测结果")
	}
	p := l.Job.Plan
	rows, e := all[Row](tx, "row", -1)
	if e != nil {
		return r, e
	}
	r.Similar = Matches(r, rows)
	var row Row
	if e = fetch(tx, "row", key, &row); e != nil {
		return r, e
	}
	r.Grade = s.cfg.Scheme(p.Scheme).Grade(p, r.Data)
	if l.Job.Revision == s.cfg.Revision && row.Account != 0 {
		row.Running = false
		row.Notice = ""
		if row.Inactive {
			row.Notice = "不在当前调度池"
		}
		row.Interval, row.Hits = Advance(p, row, r)
		if l.Job.Recovering && (r.Error != "" || r.Candy != "pass" || len(r.Turns) != p.Rounds) {
			row.Interval = p.Recovery
			row.Notice = "等待恢复复检"
		} else if r.Error == "" || r.Owner == "provider" {
			row.Last = &r
		} else {
			row.Notice = r.Error
		}
		row.Next = r.At + int64(row.Interval*60)
		refresh(&row, p, s.cfg)
		if e = put(tx, "row", key, r.At, row); e != nil {
			return r, e
		}
	}
	if _, e = tx.Exec("DELETE FROM items WHERE kind='lease' AND k=?", key); e != nil {
		return r, e
	}
	var v spend
	k := l.Day + "/" + p.Key()
	if e = fetch(tx, "spend", k, &v); e != nil {
		return r, e
	}
	v.Calls += r.Calls - l.Calls
	if !r.Unpriced || r.Calls == 0 {
		v.Cost = max(0., v.Cost+r.Cost-l.Cost)
	}
	if e = put(tx, "spend", k, r.At, v); e != nil {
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

// Keep auxiliary traffic separate from group reports. Replace the latest buckets
// so a late cancellation can also retract the last success in a bucket.
func (s *Server) collect(tx *sql.Tx, b Batch, end int64) (map[Point]*history, error) {
	if b.Collected > 0 {
		for _, t := range b.Targets {
			for _, bucket := range []int64{b.Collected - 600, b.Collected - 300} {
				k := fmt.Sprintf("%s/%d", t.IDKey(), bucket)
				if _, err := tx.Exec("DELETE FROM items WHERE (kind='live' AND k=?) OR (kind='reference' AND k IN (?,?,?))", k, k+"/1", k+"/2", k+"/3"); err != nil {
					return nil, err
				}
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
	histories := map[Point]*history{}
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
		h := histories[v.Point]
		if h == nil {
			h = &history{}
			histories[v.Point] = h
		}
		h.add(v, end)
	}
	return histories, rows.Err()
}
