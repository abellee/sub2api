package schedulerd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	s "github.com/Wei-Shaw/sub2api/internal/scheduling"
)

func TestTrialProgressAndRotation(t *testing.T) {
	r := s.Request{Through: 1200, Trials: []s.Trial{
		{Source: s.Source{Group: 94, ID: 1943}, Since: 500, Target: 20, CacheMin: 90, Samples: 17, Rate: 96.15, FirstSamples: 19, FirstTarget: 20, FirstMS: 4060, FirstMaxMS: 15000},
		{Source: s.Source{Group: 94, ID: 1925}, LastFocus: 600, Focused: true, HistorySamples: 500, HistoryRate: 99, Target: 20, CacheMin: 90},
		{Source: s.Source{Group: 94, ID: 20}, Since: 100, Target: 20, CacheMin: 90},
		{Source: s.Source{Group: 94, ID: 21}, Since: 150, Target: 20, CacheMin: 90},
		{Source: s.Source{Group: 6, ID: 1925}, Since: 500, Target: 20, CacheMin: 90},
	}}
	p := Build(r)
	for i, want := range []bool{true, false, true, false, true} {
		if p.Trials[i].Focused != want {
			t.Fatalf("trial %d: %+v", i, p)
		}
	}
	if p.Trials[0].Weight != 5 {
		t.Fatal(p)
	}
	r.Trials[0].FirstMS = 20000
	if progress(r.Trials[0]) != 0 {
		t.Fatal("slow source received a progress bonus")
	}
	r.Trials[0].FirstMS = 1000
	r.Trials[0].Rate = 70
	if progress(r.Trials[0]) != 0 {
		t.Fatal("low cache received a progress bonus")
	}
	r.Trials[2].LastFocus = 1190
	r.Trials[2].Focused = true
	if !Build(r).Trials[2].Focused {
		t.Fatal("active waiting seat displaced")
	}
	r.Through = 1800
	if !Build(r).Trials[3].Focused {
		t.Fatal("waiting source starved")
	}
}

func TestScore(t *testing.T) {
	a := s.Evidence{Outputs: 100, Followups: 80, Cache: .96, First: 100, MedianMS: 2000}
	b, c, d := a, a, a
	b.Slow = 40
	c.Failed = 5
	d.Cache = .62
	p := Build(s.Request{Accounts: []s.Evidence{a, b, c, d, {}}})
	for _, v := range p.Ratings[1:4] {
		if *v.Score >= *p.Ratings[0].Score || *v.Bias >= *p.Ratings[0].Bias {
			t.Fatal("inferior peer received a higher weight")
		}
	}
	if *p.Ratings[4].Bias != 0 || *p.Ratings[4].Score != 70 {
		t.Fatal("missing data must stay neutral")
	}
}

func TestPrivatePlan(t *testing.T) {
	token := strings.Repeat("x", 32)
	h := Handler(token, "test")
	valid := fmt.Sprintf(`{"Version":1,"Through":%d}`, time.Now().Unix())
	for _, v := range []struct {
		body, auth string
		code       int
	}{
		{valid, "", 401}, {valid, "Bearer " + token, 200}, {valid + "{}", "Bearer " + token, 400},
		{strings.Replace(valid, "1,", "2,", 1), "Bearer " + token, 400}, {`{"Version":1,"Through":1}`, "Bearer " + token, 400},
		{strings.Replace(valid, "{", `{"credentials":"x",`, 1), "Bearer " + token, 400},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/v1/plan", strings.NewReader(v.body))
		r.Header.Set("Authorization", v.auth)
		h.ServeHTTP(w, r)
		if w.Code != v.code {
			t.Fatalf("expected %d got %d", v.code, w.Code)
		}
	}
}
