package effects

type BalanceRequest struct {
	EffectID string `json:"effect_id"`
	EventID  string `json:"event_id"`
	UserID   int64  `json:"user_id"`
	ItemID   int64  `json:"item_id"`
	Amount   string `json:"amount"`
	Note     string `json:"note"`
}

// Reuse wallet precision and limits without the deduction percentages.
func ValidateBalance(amount string) error {
	return (CreditConfig{Credit: amount, MinPercent: 100, ExhaustPercent: 100}).Validate()
}
