package effects

import (
	"errors"
	"time"
)

type ItemDeductionLimit struct {
	Amount   string `json:"amount"`
	Duration int64  `json:"duration"`
	Unit     string `json:"unit"`
}

func (l ItemDeductionLimit) Validate() error {
	if l.Duration < 1 || (l.Unit != "hour" && l.Unit != "day") || (l.Unit == "hour" && l.Duration > 87600) || (l.Unit == "day" && l.Duration > 3650) {
		return errors.New("抵扣限额时长须为 1 小时～3650 天的整数")
	}
	return (CreditConfig{Credit: l.Amount, MinPercent: 100, ExhaustPercent: 100}).Validate()
}

func (l ItemDeductionLimit) Window() time.Duration {
	unit := time.Hour
	if l.Unit == "day" {
		unit = 24 * time.Hour
	}
	return time.Duration(l.Duration) * unit
}
