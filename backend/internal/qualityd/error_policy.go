package qualityd

import "errors"

type RecoveryStep struct {
	Samples, SuccessPercent, ConcurrencyPercent, PriorityPercent int
}

type ErrorPolicy struct {
	GroupMaxPercent                                                                float64
	Enabled, Gradual, KeepLast                                                     bool
	WindowSeconds, Consecutive, MinSamples, ErrorPercent, CooldownSeconds          int
	TrialSeconds, FirstConcurrency, FirstSuccesses, BackoffSamples, BackoffPercent int
	Steps                                                                          [3]RecoveryStep
}

func DefaultErrorPolicy() ErrorPolicy {
	return ErrorPolicy{Gradual: true, KeepLast: true, WindowSeconds: 60, Consecutive: 3, MinSamples: 10, ErrorPercent: 50, CooldownSeconds: 60,
		TrialSeconds: 10, FirstConcurrency: 1, FirstSuccesses: 3, BackoffSamples: 5, BackoffPercent: 80,
		Steps: [3]RecoveryStep{{10, 90, 10, 25}, {20, 95, 30, 50}, {20, 95, 60, 75}}}
}
func (p ErrorPolicy) Validate() error {
	if p == (ErrorPolicy{}) {
		return nil
	}
	for _, v := range []int{p.WindowSeconds, p.CooldownSeconds, p.TrialSeconds} {
		if v < 1 || v > 86400 {
			return errors.New("统计、冷却和试运行间隔须为 1～86400 秒")
		}
	}
	for _, v := range []int{p.Consecutive, p.MinSamples, p.FirstConcurrency, p.FirstSuccesses, p.BackoffSamples} {
		if v < 1 || v > 10000 {
			return errors.New("次数和并发须为 1～10000 的整数")
		}
	}
	if p.GroupMaxPercent < 0 || p.GroupMaxPercent > 100 {
		return errors.New("分组报错率须为 0～100%")
	}
	if p.ErrorPercent < 1 || p.ErrorPercent > 100 || p.BackoffPercent < 1 || p.BackoffPercent > 100 {
		return errors.New("报错率和回退成功率须为 1～100%")
	}
	var prev RecoveryStep
	for _, v := range p.Steps {
		if v.Samples < p.BackoffSamples || v.Samples > 10000 || v.SuccessPercent < p.BackoffPercent || v.SuccessPercent > 100 {
			return errors.New("晋级样本数和成功率不能低于回退条件，最多 10000 次、100%")
		}
		if v.PriorityPercent <= prev.PriorityPercent || v.PriorityPercent > 100 || v.ConcurrencyPercent < 1 || v.ConcurrencyPercent < prev.ConcurrencyPercent || v.ConcurrencyPercent > 100 {
			return errors.New("优先级恢复比例须递增，并发比例不能降低，范围为 1～100%")
		}
		prev = v
	}
	return nil
}
