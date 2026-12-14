package lottery

import (
	"errors"
	"math"
)

type EmberRange struct {
	Min         float64 `json:"min"`
	Max         float64 `json:"max"`
	Probability float64 `json:"probability"`
}
type EmberRewards struct {
	Budget float64      `json:"budget"`
	Ranges []EmberRange `json:"ranges"`
}

func (c AirdropConfig) IsEmber() bool { return c.Effect == "ember-echo" }
func units(n, scale float64) int64    { return int64(math.Round(n * scale)) }
func validUnits(n, scale float64) bool {
	return n > 0 && n <= 999999999 && float64(units(n, scale))/scale == n
}
func (r *EmberRewards) Validate() error {
	if r == nil || !validUnits(r.Budget, 100) || len(r.Ranges) == 0 || len(r.Ranges) > 100 {
		return errors.New("请设置有效的发放上限和 1 至 100 档奖励")
	}
	var total int64
	for i, v := range r.Ranges {
		if !validUnits(v.Min, 100) || !validUnits(v.Max, 100) || v.Min > v.Max || v.Max > r.Budget || !validUnits(v.Probability, 10000) {
			return errors.New("奖励区间、金额精度或概率无效")
		}
		for _, other := range r.Ranges[:i] {
			if v.Min <= other.Max && v.Max >= other.Min {
				return errors.New("奖励区间不能重叠")
			}
		}
		total += units(v.Probability, 10000)
	}
	if total > 1000000 {
		return errors.New("中奖概率之和超过 100%")
	}
	return nil
}

// 把加成分配给全部档位，中奖率达到 100% 后保留各档相对权重。
func (r EmberRewards) Pick(roll, spent int64, weight float64) (int64, int64) {
	var total int64
	for _, v := range r.Ranges {
		total += units(v.Probability, 10000)
	}
	ticket := int64(float64(roll) / math.Min(weight, 1000000/float64(total)))
	for _, v := range r.Ranges {
		ticket -= units(v.Probability, 10000)
		if ticket < 0 {
			return units(v.Min, 100), min(units(v.Max, 100), units(r.Budget, 100)-spent)
		}
	}
	return 0, 0
}
