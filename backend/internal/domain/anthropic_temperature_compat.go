package domain

// GroupAnthropicTemperatureCompat replaces explicit numeric temperatures before model validation.
type GroupAnthropicTemperatureCompat struct {
	Enabled     bool    `json:"enabled"`
	Temperature float64 `json:"temperature"`
}
