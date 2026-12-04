package effects

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
)

// Amounts use 1e-8 dollars, the same precision as the system wallet.
type CreditConfig struct {
	Credit         string `json:"credit,omitempty"`
	MinPercent     int    `json:"min_percent,omitempty"`
	ExhaustPercent int    `json:"exhaust_percent,omitempty"`
}

var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,10})(\.[0-9]{1,40})?$`)

func Units(value string) (int64, error) {
	if !amountPattern.MatchString(value) {
		return 0, errors.New("invalid credit amount")
	}
	r, ok := new(big.Rat).SetString(value)
	if !ok {
		return 0, errors.New("invalid credit amount")
	}
	r.Mul(r, big.NewRat(100000000, 1))
	n := new(big.Int).Quo(r.Num(), r.Denom()) // Never deduct more than the charge.
	if !n.IsInt64() {
		return 0, errors.New("credit amount too large")
	}
	return n.Int64(), nil
}

func Money(n int64) string { return fmt.Sprintf("%d.%08d", n/100000000, n%100000000) }

func (c CreditConfig) Validate() error {
	n, err := Units(c.Credit)
	if err != nil || n <= 0 || n > 1000000*100000000 || c.MinPercent < 1 || c.MinPercent > 100 || c.ExhaustPercent < 1 || c.ExhaustPercent > 100 {
		return errors.New("额度须为 0.00000001～1000000，抵扣比例和尾额比例须为 1～100 的整数")
	}
	// Item credit itself must be exactly representable at wallet precision.
	r, _ := new(big.Rat).SetString(c.Credit)
	r.Mul(r, big.NewRat(100000000, 1))
	if !r.IsInt() {
		return errors.New("额度最多保留 8 位小数")
	}
	return nil
}

func Deduct(c CreditConfig, initial, remaining, charge int64) (int64, error) {
	if err := c.Validate(); err != nil {
		return 0, err
	}
	if initial <= 0 || remaining <= 0 || remaining > initial || charge <= 0 {
		return 0, errors.New("no available credit or charge")
	}
	cap := min(remaining, charge)
	if remaining*100 <= initial*int64(c.ExhaustPercent) {
		return cap, nil
	}
	low := max(int64(1), (cap*int64(c.MinPercent)+99)/100)
	n, err := rand.Int(rand.Reader, big.NewInt(cap-low+1))
	if err != nil {
		return 0, err
	}
	return low + n.Int64(), nil
}

type CreditRequest struct {
	EffectID        string `json:"effect_id"`
	EventID         string `json:"event_id"`
	UserID          int64  `json:"user_id"`
	APIKeyID        int64  `json:"api_key_id"`
	RequestID       string `json:"request_id"`
	ItemID          int64  `json:"item_id"`
	Amount          string `json:"amount"`
	RemainingCredit string `json:"remaining_credit"`
}

type CreditSystem interface {
	ApplyUsageCredit(context.Context, CreditRequest) error
}

// Execute calls the system's dedicated settlement API; reads never execute effects.
func Execute(ctx context.Context, system CreditSystem, request CreditRequest) error {
	return system.ApplyUsageCredit(ctx, request)
}
