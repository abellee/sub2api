package lottery

import (
	"errors"
	"time"
)

type AirdropPrize struct {
	ItemID      int64  `json:"item_id"`
	Name        string `json:"name"`
	Quantity    int    `json:"quantity"`
	Probability int    `json:"probability"`
}
type AirdropConfig struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Enabled     bool           `json:"enabled"`
	Mode        string         `json:"mode"`
	Date        string         `json:"date,omitempty"`
	StartTime   string         `json:"start_time"`
	EndTime     string         `json:"end_time"`
	Prizes      []AirdropPrize `json:"prizes"`
	StaySeconds int64          `json:"stay_seconds"`
	NotifyStart []string       `json:"notify_start"`
	NotifyEnd   []string       `json:"notify_end"`
}

func (c AirdropConfig) Validate() error {
	invalid := errors.New("空投配置无效：请选择道具、数量、概率和有效的时间范围")
	if c.Name == "" || len([]rune(c.Name)) > 100 || len(c.Prizes) < 1 || len(c.Prizes) > 20 || c.StaySeconds < 1 || c.StaySeconds > 604800 {
		return invalid
	}
	for _, channels := range [][]string{c.NotifyStart, c.NotifyEnd} {
		seen := map[string]bool{}
		for _, ch := range channels {
			if ch != "browser" && ch != "group" || seen[ch] {
				return invalid
			}
			seen[ch] = true
		}
	}
	for _, v := range []string{c.StartTime, c.EndTime} {
		parsed, err := time.Parse("15:04", v)
		if err != nil || parsed.Format("15:04") != v {
			return invalid
		}
	}
	if c.StartTime == c.EndTime {
		return invalid
	}
	if c.Mode == "once" {
		parsed, err := time.Parse("2006-01-02", c.Date)
		if err != nil || parsed.Format("2006-01-02") != c.Date {
			return invalid
		}
	} else if c.Mode != "daily" {
		return invalid
	}
	seen := map[int64]bool{}
	total := 0
	for _, p := range c.Prizes {
		if p.ItemID <= 0 || p.ItemID > 9007199254740991 || seen[p.ItemID] || p.Quantity < 1 || p.Quantity > 1000000 || p.Probability < 0 || p.Probability > 1000000 {
			return invalid
		}
		seen[p.ItemID] = true
		total += p.Probability
	}
	if total > 1000000 {
		return errors.New("空投道具概率合计不能超过 100%")
	}
	return nil
}
func (c AirdropConfig) Window(day time.Time) (time.Time, time.Time) {
	date := day.In(Beijing()).Format("2006-01-02")
	start, _ := time.ParseInLocation("2006-01-02 15:04", date+" "+c.StartTime, Beijing())
	end, _ := time.ParseInLocation("2006-01-02 15:04", date+" "+c.EndTime, Beijing())
	if !end.After(start) {
		end = end.AddDate(0, 0, 1)
	}
	return start, end
}
func (c AirdropConfig) Pick(roll int) *AirdropPrize {
	if roll < 0 || roll >= 1000000 {
		return nil
	}
	for _, p := range c.Prizes {
		if roll < p.Probability {
			prize := p
			return &prize
		}
		roll -= p.Probability
	}
	return nil
}
