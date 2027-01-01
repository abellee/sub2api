package domain

// AggregateKey keeps the default group in api_keys.group_id. An empty protocol
// map means that the client model and switching strategy choose the group.
type AggregateKey struct {
	GroupIDs  []int64                   `json:"group_ids"`
	Strategy  string                    `json:"strategy"`
	Protocols map[string]AggregateRoute `json:"protocols,omitempty"`
}

type AggregateRoute struct {
	GroupID      int64  `json:"group_id"`
	DefaultModel string `json:"default_model"`
}
