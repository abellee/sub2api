// Package scheduling defines the private, aggregate-only planning protocol.
package scheduling

import "math"

const (
	Version  = 1
	Lifetime = 180
	MaxBytes = 8 << 20
)

type Key struct {
	Group, Account int64
	Model          string
}

type Evidence struct {
	Key
	Outputs, Followups, First, Slow, Failed int
	Cache, MedianMS                         float64
}

// Baseline is the gateway's compatibility policy. Scale useful ranges before
// applying 40/30/30. Missing observations stay neutral, never perfect.
func (e Evidence) Baseline() float64 {
	blend := func(v float64, n int) float64 { return .70 + (min(1, max(0, v))-.70)*min(1, float64(n)/20) }
	cache := blend((e.Cache-.6)/.4, e.Followups)
	first := blend(.7*5000/(5000+e.MedianMS)+.3*(1-float64(e.Slow)/float64(max(1, e.First))), e.First)
	total := e.Outputs + e.Failed
	success := blend(1-10*float64(e.Failed)/float64(max(1, total)), total)
	return math.Round(100*(40*cache+30*first+30*success)) / 100
}

type Source struct{ Group, ID int64 }
type Trial struct {
	Source
	Since, LastFocus                    int64
	Focused                             bool
	HistoryRate                         float64
	HistorySamples, Target              int
	Samples, FirstSamples, FirstTarget  int
	Rate, CacheMin, FirstMS, FirstMaxMS float64
}
type Request struct {
	Version  int
	Through  int64
	Accounts []Evidence
	Trials   []Trial
}
type Rating struct {
	Key
	Score, Bias *float64
}
type Assignment struct {
	Source
	Focused bool
	Weight  float64
}
type Plan struct {
	Version int
	Through int64
	Ratings []Rating
	Trials  []Assignment
}
