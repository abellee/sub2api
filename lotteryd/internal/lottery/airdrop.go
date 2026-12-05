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
	ID            int64          `json:"id"`
	Name          string         `json:"name"`
	Effect        string         `json:"effect,omitempty"`
	Audience      string         `json:"audience,omitempty"`
	UserIDs       []int64        `json:"user_ids,omitempty"`
	LidImageAsset string         `json:"lid_image_asset,omitempty"`
	Enabled       bool           `json:"enabled"`
	Mode          string         `json:"mode"`
	Date          string         `json:"date,omitempty"`
	StartTime     string         `json:"start_time"`
	EndTime       string         `json:"end_time"`
	Prizes        []AirdropPrize `json:"prizes"`
	StaySeconds   int64          `json:"stay_seconds"`
	NotifyStart   []string       `json:"notify_start"`
	NotifyEnd     []string       `json:"notify_end"`
}

func (c AirdropConfig) Validate() error {
	invalid := errors.New("空投配置无效：请选择道具、数量、概率和有效的时间范围")
	if c.LidImageAsset != "" {
		if len(c.LidImageAsset) != 64 {
			return errors.New("空投箱盖图片无效")
		}
		for _, ch := range c.LidImageAsset {
			if !(ch >= 'a' && ch <= 'f' || ch >= '0' && ch <= '9') {
				return errors.New("空投箱盖图片无效")
			}
		}
	}
	if c.Effect != "" && c.Effect != "classic" && c.Effect != "military" {
		return errors.New("不支持的空投特效")
	}
	if c.Audience != "" && c.Audience != "all" && c.Audience != "users" {
		return errors.New("空投投放范围无效")
	}
	if c.Audience == "users" && len(c.UserIDs) == 0 || len(c.UserIDs) > 500 || c.Audience != "users" && len(c.UserIDs) > 0 {
		return errors.New("请选择 1 至 500 位空投接收用户")
	}
	users := map[int64]bool{}
	for _, id := range c.UserIDs {
		if id <= 0 || id > 9007199254740991 || users[id] {
			return errors.New("空投接收用户无效或重复")
		}
		users[id] = true
	}
	if c.Name == "" || len([]rune(c.Name)) > 100 || len(c.Prizes) < 1 || len(c.Prizes) > 20 || c.StaySeconds < 1 || c.StaySeconds > 604800 {
		return invalid
	}
	for _, channels := range [][]string{c.NotifyStart, c.NotifyEnd} {
		seen := map[string]bool{}
		for _, ch := range channels {
			if c.Audience == "users" && ch == "group" {
				return errors.New("指定用户空投不支持公开群通知")
			}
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
func (c AirdropConfig) AllowsUser(uid int64) bool {
	if uid <= 0 {
		return false
	}
	if c.Audience == "" || c.Audience == "all" {
		return true
	}
	if c.Audience != "users" {
		return false
	}
	for _, id := range c.UserIDs {
		if id == uid {
			return true
		}
	}
	return false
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
