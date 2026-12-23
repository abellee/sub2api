package qualityd

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestQualityAttribution(t *testing.T) {
	v := Live{N: 8}
	for _, c := range []struct {
		owner, phase, kind string
		code               int
		business, canceled bool
		want               string
	}{
		{"provider", "upstream", "", 502, false, false, "provider"}, {"provider", "upstream", "", 429, false, false, "provider"}, {"provider", "upstream", "", 499, false, false, "client"}, {"provider", "upstream", "", 503, false, true, "client"}, {"client", "auth", "", 403, false, false, "client"}, {"provider", "upstream", "invalid_request_error", 400, false, false, "client"}, {"client", "request", "insufficient_balance", 429, true, false, "client"}, {"platform", "routing", "", 503, false, false, "platform"}, {"provider", "upstream", "", 429, true, false, "platform"}, {"provider", "upstream", "", 400, false, false, "unknown"}, {"", "", "", 0, false, false, "unknown"},
	} {
		got := Cause(c.owner, c.phase, c.kind, c.code, c.business, c.canceled)
		require.Equal(t, c.want, got)
		v.Count(got)
	}
	require.Equal(t, 80., v.Data()["success"])
	require.Equal(t, 5, v.Client)
	require.Equal(t, 2, v.Platform)
	require.Equal(t, 2, v.Unknown)
	require.Empty(t, Live{Client: 10, Platform: 50, Unknown: 3}.Data())
}
func TestQualityRules(t *testing.T) {
	c := Defaults()
	require.NoError(t, c.Validate())
	p := DefaultPlan()
	s := c.Schemes[0]
	data := map[string]float64{"candy": 0, "first": 1000}
	p.Candy = "ignore"
	g := s.Grade(p, data)
	require.Equal(t, 100., g.Score)
	require.False(t, g.Excluded)
	require.NotContains(t, g.Parts, "candy")
	require.NotContains(t, g.Parts, "cache")
	p.Candy = "score"
	require.Equal(t, 66.7, s.Grade(p, data).Score)
	p.Candy = "exclude"
	s.Disabled = []string{"candy"}
	rowWithCandy := Row{Last: &Result{Data: data}, Evidence: Evidence{Effective: 100, Metrics: map[string]float64{"first": 100}}}
	mixGrades(&rowWithCandy, p, s, rowWithCandy.Last)
	g = rowWithCandy.Grade
	require.True(t, g.Excluded)
	require.Equal(t, "candy", g.Reason)
	p.Max = 100
	row := Row{}
	for _, want := range []int{30, 30, 60, 60, 60, 100, 100, 100, 100} {
		row.Interval, row.Hits = Advance(p, row, Result{Grade: Grade{Score: 94, Known: true}})
		require.Equal(t, want, row.Interval)
	}
	n, h := Advance(p, row, Result{Error: "中断"})
	require.Equal(t, p.Min, n)
	require.Zero(t, h)
	single := Row{Evidence: Evidence{Effective: 1, SameModel: 1, Confidence: .05, Metrics: map[string]float64{"success": 0}}}
	mixGrades(&single, p, s, nil)
	require.True(t, single.Known)
	require.True(t, single.Provisional)
	require.Zero(t, single.Score)
}

func TestMissingMetricsDoNotCountAsZero(t *testing.T) {
	p := DefaultPlan()
	s := Defaults().Schemes[0]
	s.Weights = map[string]float64{"first": 40, "cache": 60}
	s.Gates["cache"] = 50
	first := map[string]float64{"first": 200}
	g := s.Grade(p, first)
	require.True(t, g.Known)
	require.Equal(t, 100., g.Score)
	require.Equal(t, .4, g.Coverage)
	require.Equal(t, map[string]float64{"first": 100}, g.Parts)
	require.NotContains(t, first, "cache")
	require.False(t, g.Excluded)
	require.False(t, s.Grade(p, nil).Known)
	require.True(t, s.Grade(p, map[string]float64{"first": 200, "cache": 0}).Excluded)
	onlyCache := s.Grade(p, map[string]float64{"cache": 100})
	require.Equal(t, 100., onlyCache.Score)
	require.Equal(t, .6, onlyCache.Coverage)
	zero := s.Grade(p, map[string]float64{"cache": 0})
	require.True(t, zero.Known)
	require.Zero(t, zero.Score)
	require.Contains(t, zero.Parts, "cache")
	require.False(t, s.Grade(p, map[string]float64{"speed": 10}).Known)
	s.Disabled = []string{"cache"}
	g = s.Grade(p, first)
	require.Equal(t, 100., g.Score)
	require.NotContains(t, g.Parts, "cache")
}

func TestRealFirstTurnAndFollowup(t *testing.T) {
	p := DefaultPlan()
	p.PassiveOnly = true
	s := Defaults().Schemes[0]
	s.Weights = map[string]float64{"first": 30, "cache": 45, "keep": 25}
	var h history
	h.add(Live{Bucket: 300, N: 1, Classified: true, Cold: Timing{1, 200, 200}}, 330)
	r := Row{Evidence: h.summarize(330)}
	mixGrades(&r, p, s, nil)
	require.True(t, r.Provisional)
	require.Equal(t, 100., r.Score)
	require.InDelta(t, .4, r.Coverage, .0001)
	require.Equal(t, r.RealScore, r.Score)
	require.NotContains(t, r.Evidence.Metrics, "cache")
	require.NotContains(t, r.Evidence.Parts, "cache")
	require.NotContains(t, r.Evidence.Parts, "keep")
	h.add(Live{Bucket: 330, N: 1, Classified: true, Input: 1000, Read: 950, Followups: 1}, 360)
	r.Evidence = h.summarize(360)
	mixGrades(&r, p, s, nil)
	require.Equal(t, 100., r.Score)
	require.Equal(t, 95., r.Evidence.Metrics["cache"])
}

func TestZeroMinuteActiveChecksAndWindowAverage(t *testing.T) {
	p := DefaultPlan()
	p.Model = "test"
	p.Min = 0
	require.NoError(t, p.Validate())
	interval, _ := Advance(p, Row{}, Result{Grade: Grade{Score: 95, Known: true}})
	require.Zero(t, interval)

	p.Mix = &Mix{Real: 0, Active: 100, Load: 0}
	r := Row{ActiveMetrics: map[string]float64{"success": 78}, ActiveSamples: 4}
	scheme := Defaults().Schemes[0]
	for metric := range scheme.Weights {
		scheme.Weights[metric] = 0
	}
	scheme.Weights["success"] = 100
	scheme.Bounds["success"] = [2]float64{100, 0}
	mixGrades(&r, p, scheme, nil)
	require.True(t, r.ActiveKnown)
	require.Equal(t, 78., r.Active)
	require.Equal(t, 4, r.ActiveSamples)
}

type transportFn func(*http.Request) (*http.Response, error)

func (f transportFn) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestQualityConversation(t *testing.T) {
	old := Client
	defer func() { Client = old }()
	p := DefaultPlan()
	p.Candy = "exclude"
	p.Model = "test"
	p.Delay = 0
	p.Hold = 0
	p.Tokens = 256
	in := Input{URL: "https://example.invalid", Key: "secret-value", Prompt: "candy?", Answer: "1", Job: Job{Plan: p}}
	var calls int
	var session string
	Client = &http.Client{Transport: transportFn(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		answer := "some private text"
		if strings.Contains(string(body), "candy?") {
			answer = "<final_answer>2</final_answer>"
		} else {
			if session == "" {
				session = r.Header.Get("session_id")
			}
			require.Equal(t, session, r.Header.Get("session_id"))
			if calls > 2 {
				require.Contains(t, string(body), "some private text")
			}
		}
		raw := fmt.Sprintf("data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"model\":\"test\",\"system_fingerprint\":\"raw-fp\",\"usage\":{\"input_tokens\":300,\"output_tokens\":3,\"input_tokens_details\":{\"cached_tokens\":240}}}}\n\n", answer)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}
	r := Probe(context.Background(), in)
	require.Equal(t, "wrong", r.Candy)
	require.Equal(t, 1, calls)
	require.Empty(t, r.Turns)
	calls = 0
	in.Job.Plan.Candy = "ignore"
	in.Job.Plan.Rounds = 10
	require.NoError(t, in.Job.Plan.Validate())
	r = Probe(context.Background(), in)
	require.Empty(t, r.Error)
	require.Equal(t, 11, calls)
	require.Len(t, r.Turns, 10)
	require.Equal(t, 80., r.Data["keep"])
	require.Equal(t, 9, r.ReuseSamples)
	require.Equal(t, 80., *r.MinReuse)
	require.Equal(t, 80., r.Data["cache"])
	require.Equal(t, 80., r.Data["minReuse"])
	require.Equal(t, 0., r.Data["reuseSpread"])
	require.Equal(t, 0., r.Data["cacheSpread"])
	require.NotContains(t, r.Data, "fingerprint")
	require.Nil(t, r.Dubias)
	require.Equal(t, 100., r.Data["success"])
	raw, _ := json.Marshal(r)
	for _, v := range []string{in.Key, "some private text", "raw-fp", in.Prompt} {
		require.NotContains(t, string(raw), v)
	}
	calls = 0
	session = ""
	in.Job.Plan.Rounds = 1
	require.NoError(t, in.Job.Plan.Validate())
	r = Probe(context.Background(), in)
	require.Len(t, r.Turns, 1)
	require.NotContains(t, r.Data, "cache")
	require.NotContains(t, r.Data, "keep")
	require.NotContains(t, r.Data, "fingerprint")
	require.NotContains(t, r.Data, "firstSpread")
	require.NotContains(t, r.Data, "minReuse")
	in.Job.Plan.Rounds = 0
	require.ErrorContains(t, in.Job.Plan.Validate(), "对话轮次应为正整数")
	in.Job.Plan.Rounds = 1
	Client = &http.Client{Transport: transportFn(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"invalid_request_error"}}`))}, nil
	})}
	in.Job.Plan.Candy = "off"
	r = Probe(context.Background(), in)
	require.Equal(t, "client", r.Owner)
	require.NotContains(t, r.Data, "success")
}
func TestQualityReuse(t *testing.T) {
	r := Result{Data: map[string]float64{}, Turns: []Turn{
		{Input: 23938}, {Input: 29017, Read: 23936}, // Growing context, nearly full reuse.
		{Input: 30000, Read: 29500}, {Input: 31000, Read: -1},
		{Input: 1000, Read: 1000}, {Input: 2000, Read: 2001},
		{Input: 3000, Read: 0}, {Error: "timeout"},
	}}
	r.measureVariation(8)
	require.Equal(t, 3, r.ReuseSamples)
	require.InDelta(t, 99.9916, *r.Turns[1].Reuse, .0001)
	require.Equal(t, 100., *r.Turns[2].Reuse)
	for _, i := range []int{0, 3, 4, 5, 7} {
		require.Nil(t, r.Turns[i].Reuse)
	}
	require.Zero(t, *r.MinReuse)
	require.InDelta(t, 66.6639, r.Data["reuse"], .0001)
	require.NotContains(t, r.Data, "keep")
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"MinReuse":0`)
	require.Contains(t, string(raw), `"Reuse":0`)

	var h history
	h.add(Live{Bucket: 30, ReuseSum: 150, ReuseSamples: 2}, 120)
	h.add(Live{Bucket: 60, ReuseSum: 90, ReuseSamples: 1}, 120)
	h.add(Live{Bucket: 90, ReuseSum: 50, ReuseSamples: 1, Source: 1}, 120)
	require.Equal(t, 3, h.exact.Real.ReuseSamples)
	require.Equal(t, 240., h.exact.Real.ReuseSum)
}

func TestQualityVariation(t *testing.T) {
	r := Result{Data: map[string]float64{}, Turns: []Turn{
		{First: 400, Visible: 500, Rate: 65, Input: 900, Read: 0},
		{First: 800, Visible: 900, Rate: 40, Input: 1000, Read: 900},
		{First: 200, Visible: 320, Rate: 50, Input: 1250, Read: 1000},
		{First: 300, Input: 1400, Read: -1},
		{First: 9900, Visible: 9999, Rate: 1, Input: 1500, Read: 0, Error: "timeout"},
	}}
	r.measureVariation(5)
	v := r.Variation
	require.Equal(t, map[string]float64{
		"cache": 100. * 1900 / 2250, "reuse": 100, "minReuse": 100, "firstSpread": 600, "visibleSpread": 580,
		"cacheSpread": 10, "reuseSpread": 0, "speedSpread": 25,
	}, r.Data)
	require.Equal(t, SampleRange{N: 4, Min: 200, Max: 800, MinRound: 3, MaxRound: 2}, v.First)
	require.Equal(t, SampleRange{N: 3, Min: 320, Max: 900, MinRound: 3, MaxRound: 2}, v.Visible)
	require.Equal(t, SampleRange{N: 3, Min: 40, Max: 65, MinRound: 2, MaxRound: 1}, v.Speed)
	require.Equal(t, SampleRange{N: 2, Min: 80, Max: 90, MinRound: 3, MaxRound: 2}, v.Cache)
	require.Equal(t, SampleRange{N: 2, Min: 100, Max: 100, MinRound: 2, MaxRound: 2}, v.Reuse)
	require.NotContains(t, r.Data, "keep")

	var h history
	h.add(Live{Bucket: 30, Variation: &Variation{First: SampleRange{N: 1, Min: 400, Max: 400}}}, 120)
	h.add(Live{Bucket: 60, Variation: &Variation{First: SampleRange{N: 2, Min: 30, Max: 90}}}, 120)
	h.add(Live{Bucket: 90, Source: 1, Variation: &Variation{First: SampleRange{N: 1, Min: 5, Max: 5}}}, 120)
	h.add(Live{Bucket: 90}, 120)
	require.Equal(t, SampleRange{N: 3, Min: 30, Max: 400}, h.exact.Real.Variation.First)
}

func TestQualityWorkAndReport(t *testing.T) {
	s, e := Open(context.Background(), ":memory:", "test-token", "")
	require.NoError(t, e)
	defer s.Close()
	c := Defaults()
	p := DefaultPlan()
	p.Group = 2
	p.Model = "m"
	p.Enabled = true
	p.Route = true
	p.Candy = "exclude"
	p.DailyLimit = 4
	c.Plans = []Plan{p}
	require.NoError(t, s.save(c))
	require.Error(t, s.save(c))
	point := Point{2, 101, "m", "responses"}
	now := time.Now().Unix()
	bucket := now/30*30 - 30
	batch := Batch{Revision: 1, Collected: now / 30 * 30, Slots: 4, Targets: []Target{{point, "unit"}}, Live: []Live{{Point: point, Bucket: bucket, N: 8, Client: 4, Failures: 2}, {Point: point, Bucket: bucket - 30, N: 2, Unknown: 2}}}
	_, e = s.syncBatch(Batch{Revision: 1, Collected: bucket - 30, Targets: batch.Targets})
	require.NoError(t, e)
	u, e := s.syncBatch(batch)
	require.NoError(t, e)
	require.Len(t, u.Jobs, 1)
	job := u.Jobs[0]
	second, e := s.syncBatch(batch)
	require.NoError(t, e)
	require.Empty(t, second.Jobs)
	r := Result{Target: job.Target, ID: job.ID, At: now, Calls: 1, Candy: "wrong", Data: map[string]float64{"candy": 0}}
	_, e = s.finish(r)
	require.NoError(t, e)
	_, e = s.finish(r)
	require.Error(t, e)
	u, e = s.syncBatch(batch)
	require.NoError(t, e)
	require.Empty(t, u.Ranks) // No completed window, even after a failed candy test.
	var row Row
	require.NoError(t, fetch(s.db, "row", point.IDKey(), &row))
	require.Equal(t, 10, row.Real.N)
	row.Next = now
	require.NoError(t, put(s.db, "row", point.IDKey(), now, row))
	u, e = s.syncBatch(batch)
	require.NoError(t, e)
	require.Empty(t, u.Jobs)
	start, _ := time.ParseInLocation(time.DateOnly, Day(bucket), Zone)
	d, e := s.report(start)
	require.NoError(t, e)
	require.Equal(t, 4, d.Total.Real.Client)
	require.Equal(t, 2, d.Total.Real.Failures)
	c = s.cfg
	c.Plans = []Plan{p}
	c.Plans[0].DailyLimit = 100
	require.NoError(t, s.save(c))
	batch.Revision++
	u, e = s.syncBatch(batch)
	require.NoError(t, e)
	require.Len(t, u.Jobs, 1)
	require.True(t, u.Jobs[0].Recovering)
	r.ID = u.Jobs[0].ID
	r.Candy = "unknown"
	r.Error = "timeout"
	r.Data = nil
	_, e = s.finish(r)
	require.NoError(t, e)
	u, e = s.syncBatch(batch)
	require.NoError(t, e)
	require.Empty(t, u.Ranks)
	require.NoError(t, fetch(s.db, "row", point.IDKey(), &row))
	row.Next = now
	require.NoError(t, put(s.db, "row", point.IDKey(), now, row))
	u, e = s.syncBatch(batch)
	require.NoError(t, e)
	require.Len(t, u.Jobs, 1)
	r.ID = u.Jobs[0].ID
	r.Candy = "pass"
	r.Calls = 4
	r.Turns = make([]Turn, p.Rounds)
	r.Data = map[string]float64{"candy": 100, "success": 100}
	r.Error = ""
	_, e = s.finish(r)
	require.NoError(t, e)
	u, e = s.syncBatch(batch)
	require.NoError(t, e)
	require.Empty(t, u.Ranks)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", Prefix+"state", nil))
	require.Equal(t, 403, w.Code)
	w = httptest.NewRecorder()
	req := httptest.NewRequest("GET", Prefix+"state", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	s.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	require.NotContains(t, w.Body.String(), "test-token")
	series := httptest.NewRecorder()
	req = httptest.NewRequest("GET", Prefix+"series?group=2&account=101&model=m&protocol=responses", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	s.ServeHTTP(series, req)
	require.Equal(t, 200, series.Code)
	var response struct {
		Data []Sample `json:"data"`
	}
	require.NoError(t, json.Unmarshal(series.Body.Bytes(), &response))
	require.NotEmpty(t, response.Data)
}

func TestReportArchiveAndCosts(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test-token", "")
	require.NoError(t, err)
	defer s.Close()
	today, _ := time.ParseInLocation(time.DateOnly, Day(time.Now().Unix()), Zone)
	start := today.AddDate(0, 0, -40)
	p := DefaultPlan()
	p.Group = 2
	p.Enabled = true
	p.Model = "m"
	p.Candy = "exclude"
	p.Budget = 8
	s.cfg.Plans = []Plan{p}
	target := Target{Point: Point{2, 1, "m", "responses"}}
	require.NoError(t, put(s.db, "row", target.IDKey(), start.Unix(), Row{Target: target}))
	r := Result{Target: target, At: start.Unix(), Candy: "wrong", Calls: 1, Error: "test", Cost: 0.1, Grade: Grade{Excluded: true, Reason: "candy"}}
	require.NoError(t, put(s.db, "result", "a", r.At, r))
	r.Account = 0
	require.NoError(t, put(s.db, "result", "instant", r.At, r))
	report, err := s.report(start)
	require.NoError(t, err)
	require.Equal(t, 1, report.Total.CandyCalls)
	require.Equal(t, 1, report.Total.Errors)
	require.Equal(t, 8., report.Budget)
	require.Len(t, report.Advice, 1)
	require.Equal(t, "pause", report.Advice[0].Action)
	require.Contains(t, report.Advice[0].Text, "糖果测试未通过")
	require.NoError(t, put(s.db, "daily", report.Day, start.Unix(), report))
	for _, tc := range []struct {
		date string
		size int
	}{{report.Day, 0}, {Day(start.AddDate(0, 0, 1).Unix()), 1}} {
		req := httptest.NewRequest("POST", Prefix+"archive", strings.NewReader(fmt.Sprintf(`{"Before":%q}`, tc.date)))
		data, err := s.dispatch(req)
		require.NoError(t, err)
		require.Len(t, data, tc.size)
	}
}
