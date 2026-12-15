package lottery

import "errors"

type AirdropEntryCost struct {
	Kind     string `json:"kind"`
	Quantity int64  `json:"quantity,omitempty"`
	ItemID   int64  `json:"item_id,omitempty"`
	ItemName string `json:"item_name,omitempty"`
}

func (c AirdropEntryCost) Validate() error {
	if (c.Kind == "" || c.Kind == "none") && c.Quantity == 0 && c.ItemID == 0 {
		return nil
	}
	if c.Kind == "points" && c.Quantity > 0 && c.Quantity <= 1000000000000 && c.ItemID == 0 {
		return nil
	}
	if c.Kind == "item" && c.Quantity > 0 && c.Quantity <= 1000000 && c.ItemID > 0 && c.ItemID <= 9007199254740991 {
		return nil
	}
	return errors.New("参与消耗无效，请选择积分或道具并填写正整数数量")
}

// Completed searches use the normal cost until the allowance is exhausted.
func (c AirdropConfig) EntryCostFor(entries int) AirdropEntryCost {
	if c.MaxSearchesPerUser > 0 && entries >= c.MaxSearchesPerUser {
		if c.AllowExtraSearch && c.ExtraSearchCost != nil && (c.ExtraSearchesPerUser == 0 || entries < c.MaxSearchesPerUser+c.ExtraSearchesPerUser) {
			return *c.ExtraSearchCost
		}
		return AirdropEntryCost{Kind: "none"}
	}
	if c.EntryCost != nil {
		return *c.EntryCost
	}
	if points := ParticipationPoints(c.Conditions); points > 0 {
		return AirdropEntryCost{Kind: "points", Quantity: points}
	}
	return AirdropEntryCost{Kind: "none"}
}
func (c *AirdropConfig) NormalizeEntryCosts() {
	c.ReentryCost = nil // Retain decoding compatibility with old saved configurations.
	cost := c.EntryCostFor(0)
	c.EntryCost = &cost
	conditions := []ConditionDef{}
	for _, condition := range c.Conditions {
		if condition.Dimension != DimensionPointsSpend {
			conditions = append(conditions, condition)
		}
	}
	c.Conditions = conditions
}
