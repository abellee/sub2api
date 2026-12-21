package qualityd

import (
	"fmt"
	"sort"
)

// Recommendations are for the operator. They never replace completed-window routing ranks.
type Recommendation struct {
	Action, Label, Basis string
	Priority             int
}

var gateNames = map[string]string{
	"duration": "总耗时", "first": "首字耗时", "tail": "首字长尾", "cache": "续轮缓存率", "keep": "末轮保持率",
	"reuse": "本组历史复用率", "minReuse": "最低历史复用率",
	"firstSpread": "有效首字波动", "visibleSpread": "可见首字波动", "cacheSpread": "续轮缓存率波动",
	"reuseSpread": "历史复用率波动", "speedSpread": "输出速度波动",
	"success": "成功率", "speed": "输出速度", "candy": "糖果测试", "fingerprint": "指纹一致性", "inflation": "用量膨胀",
}

func assess(g Grade, pass float64, provisional bool, warning string) Recommendation {
	switch {
	case g.Excluded:
		reason := "未达到单项要求"
		if g.Reason == "low" {
			reason = fmt.Sprintf("低于合格线 %.1f 分", pass)
		} else if name := gateNames[g.Reason]; name != "" {
			reason = name + "未通过"
		}
		return Recommendation{Action: "pause", Label: "建议暂停", Basis: reason}
	case !g.Known || provisional:
		return Recommendation{Action: "observe", Label: "继续观察", Basis: "有效样本不足"}
	case g.Score < pass:
		return Recommendation{Action: "pause", Label: "建议暂停", Basis: fmt.Sprintf("低于合格线 %.1f 分", pass)}
	case warning != "":
		return Recommendation{Action: "backup", Label: "仅作备用", Basis: warning}
	default:
		return Recommendation{Action: "use", Label: "继续使用", Basis: fmt.Sprintf("达到合格线 %.1f 分", pass)}
	}
}

type choice struct {
	score  float64
	result *Recommendation
}
type choices map[string][]choice

func (groups choices) add(point Point, grade Grade, pass float64, provisional bool, warning string) *Recommendation {
	v := assess(grade, pass, provisional, warning)
	if v.Action == "use" || v.Action == "backup" {
		key := point.Key()
		groups[key] = append(groups[key], choice{grade.Score, &v})
	}
	return &v
}

func (groups choices) rank() {
	for _, group := range groups {
		sort.Slice(group, func(i, j int) bool {
			if group[i].result.Action != group[j].result.Action {
				return group[i].result.Action == "use"
			}
			return group[i].score > group[j].score
		})
		priority := 0
		for i, v := range group {
			if i == 0 || group[i-1].score != v.score || group[i-1].result.Action != v.result.Action {
				priority = i + 1
			}
			v.result.Priority = priority
			if priority == 1 && v.result.Action == "use" {
				v.result.Label = "优先使用"
			}
		}
	}
}

func (c Config) recommend(rows []Row) {
	groups := choices{}
	for i := range rows {
		r := &rows[i]
		p, ok := c.Find(r.Key())
		if !ok || !p.Enabled || r.Inactive || r.Account <= 0 || r.WindowStart == 0 {
			continue
		}
		warning := ""
		if r.Evidence.Alert {
			warning = "近 5 分钟失败或慢请求较多"
			if r.Evidence.Limited >= 2 || r.Evidence.Interrupted >= 2 {
				warning = fmt.Sprintf("近 5 分钟限流 %d 次、中断 %d 次", r.Evidence.Limited, r.Evidence.Interrupted)
			}
		}
		r.Recommendation = groups.add(r.Point, r.Grade, p.Pass, r.Provisional, warning)
		if r.Recommendation.Action == "pause" && (!r.Excluded || r.Reason == "low") && r.Shares[0] > 0 {
			// A missing measurement can cost points without indicating a slow or failed request.
			for _, key := range realMetrics {
				_, scored := r.Evidence.Parts[key]
				_, measured := r.Evidence.Metrics[key]
				if scored && !measured {
					r.Recommendation.Basis += " · " + gateNames[key] + "缺数据，按 0 分计"
					break
				}
			}
		}
	}
	groups.rank()
}
