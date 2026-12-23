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
	"success": "成功率", "speed": "输出速度", "candy": "糖果测试", "dubias": "Dubias 指纹匹配", "inflation": "用量膨胀",
}

func assess(g Grade, provisional bool, warning string) Recommendation {
	switch {
	case g.Excluded && g.Reason != "low":
		reason := "未达到单项要求"
		if name := gateNames[g.Reason]; name != "" {
			reason = name + "未通过"
		}
		return Recommendation{Action: "pause", Label: "建议暂停", Basis: reason}
	case !g.Known || provisional:
		reason := "有效样本不足"
		if g.Known && g.Coverage < .5 {
			reason = "有读数的指标权重不足一半"
		}
		return Recommendation{Action: "observe", Label: "继续观察", Basis: reason}
	case warning != "":
		return Recommendation{Action: "backup", Label: "仅作备用", Basis: warning}
	case g.Score < 50:
		return Recommendation{Action: "backup", Label: "仅作备用", Basis: "实测表现偏弱，检查低分项"}
	default:
		return Recommendation{Action: "use", Label: "继续使用", Basis: "暂未发现明显异常"}
	}
}

type choice struct {
	score  float64
	result *Recommendation
}
type choices map[string][]choice

func (groups choices) add(point Point, grade Grade, provisional bool, warning string) *Recommendation {
	v := assess(grade, provisional, warning)
	if v.Action == "use" || v.Action == "backup" {
		key := point.Key()
		groups[key] = append(groups[key], choice{grade.Score, &v})
	}
	return &v
}

func (groups choices) rank() {
	for _, group := range groups {
		sort.Slice(group, func(i, j int) bool { return group[i].score > group[j].score })
		n := len(group)
		if n >= 3 {
			median := (group[n/2].score + group[(n-1)/2].score) / 2
			for _, v := range group {
				if v.result.Action == "use" && median-v.score >= 15 {
					v.result.Action, v.result.Label = "backup", "仅作备用"
					v.result.Basis = fmt.Sprintf("比同组中位分 %.1f 低 %.1f 分", median, median-v.score)
				}
			}
		}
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
			if priority == 1 && v.result.Action == "use" && n > 1 {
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
		r.Recommendation = groups.add(r.Point, r.Grade, r.Provisional, warning)
	}
	groups.rank()
}
