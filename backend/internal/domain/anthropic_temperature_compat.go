package domain

// GroupAnthropicTemperatureCompat defaults to numeric replacement for existing groups.
type GroupAnthropicTemperatureCompat struct {
	Enabled     bool     `json:"enabled"`
	Temperature float64  `json:"temperature"`
	Remove      bool     `json:"remove,omitempty"`
	AllModels   bool     `json:"all_models,omitempty"`
	Models      []string `json:"models,omitempty"`
}
