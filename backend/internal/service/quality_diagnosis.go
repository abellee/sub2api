package service

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

var ErrDiagnosisTooLarge = errors.New("分组数据量较大，请缩短排查时间")

type DiagnosisRequest struct {
	Group   int64   `form:"group" binding:"required,gt=0"`
	Minutes int     `form:"minutes" binding:"oneof=5 30 360 1440"`
	Cache   float64 `form:"cache" binding:"min=0,max=100"`
	First   float64 `form:"first" binding:"gt=0,max=3600"`
	Error   float64 `form:"error" binding:"min=0,max=100"`
}

type GroupDiagnosis struct {
	End                                                               int64
	Cache, First, Error                                               DiagnosisMetric
	Success, Provider, Client, Platform, Unknown, Canceled, Recovered int64
	Followups, Switched, NoSession                                    int64
	FollowCache, ColdFirst, WarmFirst                                 *float64
	ColdSamples, WarmSamples                                          int64
}
type DiagnosisMetric struct {
	Value           *float64
	Samples, Weight int64
	Breach          bool
	Conclusion      string
	Accounts, Users []DiagnosisContributor
}
type DiagnosisContributor struct {
	ID, Samples, Weight int64
	Value               float64
	Without             *float64
	suspect             bool
	Matched, Worse      int
	Gap                 float64
}
type diagnosisSample struct {
	account, user                        int64
	model, endpoint, result              string
	stream, warm                         bool
	length                               int
	count, timed, elapsed                int64
	tokens, hit, followTokens, followHit int64
	follow, switched, noSession          int64
}
type observation struct {
	sum, weight, n int64
}

func (o *observation) add(x observation) { o.sum += x.sum; o.weight += x.weight; o.n += x.n }
func (o observation) minus(x observation) observation {
	return observation{o.sum - x.sum, o.weight - x.weight, o.n - x.n}
}
func (o observation) value(scale float64) *float64 {
	if o.weight == 0 {
		return nil
	}
	v := scale * float64(o.sum) / float64(o.weight)
	return &v
}
func diagnose(in DiagnosisRequest, end int64, samples []diagnosisSample) *GroupDiagnosis {
	d := &GroupDiagnosis{End: end}
	var follow, cold, warm observation
	for _, s := range samples {
		switch s.result {
		case "ok", "recovered":
			if s.result == "recovered" {
				d.Recovered += s.count
			}
			timing := observation{s.elapsed, s.timed, s.timed}
			if s.warm {
				warm.add(timing)
			} else {
				cold.add(timing)
			}
			d.Success += s.count
			d.Followups += s.follow
			d.Switched += s.switched
			d.NoSession += s.noSession
			follow.add(observation{s.followHit, s.followTokens, s.follow})
		case "provider":
			d.Provider += s.count
		case "client":
			d.Client += s.count
		case "platform":
			d.Platform += s.count
		case "unknown":
			d.Unknown += s.count
		case "cancel":
			d.Canceled += s.count
		}
	}
	d.FollowCache = follow.value(100)
	d.ColdFirst, d.WarmFirst = cold.value(.001), warm.value(.001)
	d.ColdSamples, d.WarmSamples = cold.n, warm.n
	d.Cache = analyzeMetric(samples, "cache", in.Cache)
	d.First = analyzeMetric(samples, "first", in.First)
	d.Error = analyzeMetric(samples, "error", in.Error)
	if d.Error.Breach && d.Error.Samples >= 10 {
		total := d.Client + d.Provider + d.Platform + d.Unknown
		switch {
		case total < 3:
			d.Error.Conclusion = "报错次数较少，继续观察"
		case d.Client*2 > total:
			d.Error.Conclusion = "以用户请求错误为主，先检查参数、权限和余额"
			if u := suspectID(d.Error.Users); u > 0 {
				d.Error.Conclusion = fmt.Sprintf("用户请求错误为主，优先检查用户 #%d 的请求", u)
			}
		case d.Platform*2 > total:
			d.Error.Conclusion = "以平台错误为主，先检查限额与路由"
		case d.Unknown*2 >= total:
			d.Error.Conclusion = "错误来源不够明确，需核对错误日志"
		case d.Provider*2 > total:
			if suspectID(d.Error.Accounts) > 0 || suspectID(d.Error.Users) > 0 {
				d.Error.Conclusion = "上游报错为主，" + d.Error.Conclusion
			} else {
				d.Error.Conclusion = "以上游报错为主，暂不能定位单个账号"
			}
		default:
			d.Error.Conclusion = "多类错误叠加，查看来源分布"
		}
	}
	if d.Cache.Breach && d.Cache.Samples >= 10 && d.Followups >= 5 && d.FollowCache != nil && *d.FollowCache >= in.Cache {
		d.Cache.Conclusion = "续轮缓存达标，首轮或无法识别会话的请求拉低了整体缓存"
		if a, u := suspectID(d.Cache.Accounts), suspectID(d.Cache.Users); a > 0 && u > 0 {
			d.Cache.Conclusion += fmt.Sprintf("，关注账号 #%d 和用户 #%d", a, u)
		} else if a > 0 {
			d.Cache.Conclusion += fmt.Sprintf("，关注账号 #%d", a)
		} else if u > 0 {
			d.Cache.Conclusion += fmt.Sprintf("，关注用户 #%d 的请求", u)
		}
	}
	if d.First.Breach && cold.n >= 5 && warm.n >= 5 && *d.WarmFirst <= in.First && suspectID(d.First.Accounts) == 0 && suspectID(d.First.Users) == 0 {
		d.First.Conclusion = "缓存命中时首字正常，未命中的请求拉高了平均耗时"
	}
	return d
}

// For an account, hold user and request characteristics fixed. Reverse those
// roles for a user. Compare against the rest of the stratum, excluding self.
type comparisonKey struct {
	partner         int64
	followup        bool
	model, endpoint string
	stream, warm    bool
	length          int
}
type cellKey struct {
	id int64
	comparisonKey
}
type breakdown struct {
	totals map[int64]observation
	strata map[comparisonKey]observation
	cells  map[cellKey]observation
}

func newBreakdown() breakdown {
	return breakdown{map[int64]observation{}, map[comparisonKey]observation{}, map[cellKey]observation{}}
}
func accumulate[K comparable](m map[K]observation, key K, o observation) {
	a := m[key]
	a.add(o)
	m[key] = a
}
func (b breakdown) add(id int64, k comparisonKey, x observation) {
	if id <= 0 {
		return
	}
	accumulate(b.totals, id, x)
	if k.partner <= 0 {
		return
	}
	accumulate(b.strata, k, x)
	accumulate(b.cells, cellKey{id, k}, x)
}

type gapMean struct{ sum, weight float64 }

func (b breakdown) contributors(total observation, scale, sign, limit, delta float64) []DiagnosisContributor {
	byPartner := map[int64]map[int64]gapMean{}
	for cell, v := range b.cells {
		rest := b.strata[cell.comparisonKey].minus(v)
		if v.n < 3 || rest.n < 3 {
			continue
		}
		gap := sign * (*v.value(scale) - *rest.value(scale))
		if byPartner[cell.id] == nil {
			byPartner[cell.id] = map[int64]gapMean{}
		}
		g := byPartner[cell.id][cell.partner]
		w := float64(min(v.weight, rest.weight))
		g.sum += gap * w
		g.weight += w
		byPartner[cell.id][cell.partner] = g
	}
	list := make([]DiagnosisContributor, 0)
	for id, v := range b.totals {
		val := *v.value(scale)
		if sign*(val-limit) <= 0 {
			continue
		}
		c := DiagnosisContributor{ID: id, Samples: v.n, Weight: v.weight, Value: val, Without: total.minus(v).value(scale)}
		for _, g := range byPartner[id] {
			gap := g.sum / g.weight
			c.Matched++
			c.Gap += gap
			if gap >= delta {
				c.Worse++
			}
		}
		if c.Matched > 0 {
			c.Gap /= float64(c.Matched)
		}
		c.suspect = c.Samples >= 10 && c.Worse >= 2 && 2*c.Worse > c.Matched && c.Gap >= delta && c.Without != nil && sign*(*total.value(scale)-*c.Without) > 0
		list = append(list, c)
	}
	// Rank by the total shortfall, so a single outlier cannot dominate on rate alone.
	impact := func(c DiagnosisContributor) float64 { return sign * (c.Value - limit) * float64(c.Weight) }
	sort.Slice(list, func(i, j int) bool {
		a, b := impact(list[i]), impact(list[j])
		if a == b {
			return list[i].ID < list[j].ID
		}
		return a > b
	})
	return list[:min(5, len(list))]
}
func analyzeMetric(samples []diagnosisSample, metric string, limit float64) DiagnosisMetric {
	scale, sign, delta := 100., 1., 5.
	switch metric {
	case "cache":
		sign = -1
		delta = 10
	case "first":
		scale = .001
		delta = math.Max(.5, .2*limit)
	}
	var total observation
	accounts, users := newBreakdown(), newBreakdown()
	for _, s := range samples {
		if s.result == "cancel" {
			continue
		}
		k := comparisonKey{model: s.model, endpoint: s.endpoint, stream: s.stream}
		var o observation
		switch metric {
		case "cache":
			if s.tokens <= 0 {
				continue
			}
			o = observation{s.hit, s.tokens, s.count}
			k.followup = s.follow > 0
			k.length = s.length
		case "first":
			if s.timed == 0 {
				continue
			}
			o = observation{s.elapsed, s.timed, s.timed}
			k.warm = s.warm
			k.length = s.length
		case "error":
			o = observation{0, s.count, s.count}
			if s.result != "ok" && s.result != "recovered" {
				o.sum = s.count
			}
		}
		total.add(o)
		k.partner = s.user
		accounts.add(s.account, k, o)
		k.partner = s.account
		users.add(s.user, k, o)
	}
	m := DiagnosisMetric{Value: total.value(scale), Samples: total.n, Weight: total.weight}
	if m.Value == nil {
		m.Conclusion = "暂无有效数据"
		return m
	}
	m.Breach = sign*(*m.Value-limit) > 0
	if !m.Breach {
		m.Conclusion = "在设定范围内"
		return m
	}
	m.Accounts = accounts.contributors(total, scale, sign, limit, delta)
	m.Users = users.contributors(total, scale, sign, limit, delta)
	if total.n < 10 {
		m.Conclusion = "样本不足，继续观察"
		return m
	}
	a, u := suspectID(m.Accounts), suspectID(m.Users)
	switch {
	case a > 0 && u > 0:
		m.Conclusion = fmt.Sprintf("账号 #%d 和用户 #%d 的请求均有异常迹象", a, u)
	case a > 0:
		m.Conclusion = fmt.Sprintf("多个用户在账号 #%d 上表现较差，优先排查该账号", a)
	case u > 0:
		m.Conclusion = fmt.Sprintf("用户 #%d 在多个账号上表现较差，优先排查请求特征", u)
	default:
		m.Conclusion = "未发现明确的账号或用户差异，需更多可比请求"
	}
	return m
}
func suspectID(list []DiagnosisContributor) int64 {
	for _, c := range list {
		if c.suspect {
			return c.ID
		}
	}
	return 0
}
