package lottery

import (
	"errors"
	"math"
	"strings"
	"time"
)

type AirdropPrize struct {
	PrizeType             string   `json:"prize_type,omitempty"`
	Value                 float64  `json:"value,omitempty"`
	Weight                float64  `json:"weight,omitempty"`
	Stock                 int64    `json:"stock,omitempty"`
	ItemID                int64    `json:"item_id"`
	Name                  string   `json:"name"`
	Quantity              int      `json:"quantity"`
	Probability           int      `json:"probability"`
	RepeatWinDecayPercent *float64 `json:"repeat_win_decay_percent,omitempty"`
}
type AirdropConfig struct {
	Rewards              *EmberRewards     `json:"rewards,omitempty"`
	DrawMode             string            `json:"draw_mode,omitempty"`
	EntryCost            *AirdropEntryCost `json:"entry_cost,omitempty"`
	ReentryCost          *AirdropEntryCost `json:"reentry_cost,omitempty"`
	MaxWinsPerUser       int               `json:"max_wins_per_user,omitempty"`
	MaxSearchesPerUser   int               `json:"max_searches_per_user,omitempty"`
	ExtraSearchesPerUser int               `json:"extra_searches_per_user,omitempty"`
	AllowExtraSearch     bool              `json:"allow_extra_search"`
	ExtraSearchCost      *AirdropEntryCost `json:"extra_search_cost,omitempty"`
	Timing               string            `json:"timing,omitempty"`
	Description          string            `json:"description,omitempty"`
	MaxParticipants      int64             `json:"max_participants,omitempty"`
	ShowParticipantCount bool              `json:"show_participant_count,omitempty"`
	RepeatPolicy         string            `json:"repeat_policy,omitempty"`
	RepeatGroup          string            `json:"repeat_group,omitempty"`
	Visibility           Visibility        `json:"visibility"`
	Blacklist            []string          `json:"blacklist,omitempty"`
	ConditionMatch       string            `json:"condition_match,omitempty"`
	AutoBonusPercent     float64           `json:"auto_bonus_percent,omitempty"`
	Conditions           []ConditionDef    `json:"conditions"`
	ID                   int64             `json:"id"`
	Name                 string            `json:"name"`
	Effect               string            `json:"effect,omitempty"`
	Audience             string            `json:"audience,omitempty"`
	UserIDs              []int64           `json:"user_ids,omitempty"`
	LidImageAsset        string            `json:"lid_image_asset,omitempty"`
	Enabled              bool              `json:"enabled"`
	Mode                 string            `json:"mode"`
	Date                 string            `json:"date,omitempty"`
	StartTime            string            `json:"start_time"`
	EndTime              string            `json:"end_time"`
	Prizes               []AirdropPrize    `json:"prizes"`
	StaySeconds          int64             `json:"stay_seconds"`
	NotifyPreview        []string          `json:"notify_preview,omitempty"`
	NotifyStart          []string          `json:"notify_start"`
	NotifyEnd            []string          `json:"notify_end"`

	// Legacy configurations use this rate when a prize has no individual setting.
	RepeatWinDecayPercent float64 `json:"repeat_win_decay_percent,omitempty"`
}

func (c AirdropConfig) Validate() error {
	if c.DrawMode != "" && c.DrawMode != "probability" {
		return errors.New("空投中奖方式无效")
	}
	if math.IsNaN(c.RepeatWinDecayPercent) || math.IsInf(c.RepeatWinDecayPercent, 0) || c.RepeatWinDecayPercent < 0 || c.RepeatWinDecayPercent > 100 {
		return errors.New("同奖项中奖后概率降低比例须为 0%～100%")
	}
	if c.RepeatWinDecayPercent > 0 && (c.DrawMode != "probability" || len(c.Prizes) == 0 || c.Prizes[0].PrizeType == "") {
		return errors.New("概率降低仅支持按概率开奖的空投奖池")
	}
	for _, cost := range []*AirdropEntryCost{c.EntryCost, c.ReentryCost, c.ExtraSearchCost} {
		if cost != nil {
			if err := cost.Validate(); err != nil {
				return err
			}
		}
	}
	if c.MaxWinsPerUser < 0 || c.MaxWinsPerUser > 1000000 {
		return errors.New("每人每期最多中奖次数须为 1～1000000 的整数")
	}
	if c.MaxSearchesPerUser < 0 || c.MaxSearchesPerUser > 1000000 || c.ExtraSearchesPerUser < 0 || c.ExtraSearchesPerUser > 1000000 {
		return errors.New("可抽次数须为 0～1000000 的整数，0 表示不限")
	}
	if c.Timing != "" && c.Timing != "random" && c.Timing != "fixed" {
		return errors.New("空投开启方式无效")
	}
	if _, err := NormalizeRepeatPolicy(c.RepeatPolicy); err != nil {
		return err
	}
	if len([]rune(strings.TrimSpace(c.RepeatGroup))) > 64 {
		return ErrRepeatGroupTooLong
	}
	if err := NormalizeItemVisibility(c.Visibility).Validate(); err != nil {
		return err
	}
	if c.MaxParticipants < 0 || c.AutoBonusPercent < 0 || c.AutoBonusPercent > 1000 || math.IsNaN(c.AutoBonusPercent) || math.IsInf(c.AutoBonusPercent, 0) || len(c.Conditions) > 100 || ParticipationPoints(c.Conditions) > 1000000000000 {
		return errors.New("空投参与配置无效")
	}
	if c.ConditionMatch != "" && c.ConditionMatch != MatchAll && c.ConditionMatch != MatchAny {
		return errors.New("条件关系无效")
	}
	for _, condition := range c.Conditions {
		if err := condition.validate(); err != nil {
			return err
		}
	}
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
	if !c.IsEmber() && c.Effect != "" && c.Effect != "classic" && c.Effect != "military" {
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
	if c.Name == "" || len([]rune(c.Name)) > 100 || !c.IsEmber() && len(c.Prizes) < 1 || len(c.Prizes) > 20 || c.StaySeconds < 1 || c.StaySeconds > 604800 {
		return invalid
	}
	if c.IsEmber() && len(c.NotifyPreview) != 0 {
		return errors.New("预告通知仅用于空投")
	}
	for _, channels := range [][]string{c.NotifyPreview, c.NotifyStart, c.NotifyEnd} {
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
	if c.IsEmber() {
		if len(c.Prizes) != 0 || ParticipationPoints(c.Conditions) > 0 || c.ReentryCost != nil || c.DrawMode != "" || c.AllowExtraSearch && c.ExtraSearchesPerUser == 0 || c.AllowExtraSearch && c.ExtraSearchCost == nil || !c.AllowExtraSearch && c.ExtraSearchesPerUser > 0 {
			return errors.New("余烬回响的次数或参与消耗配置无效")
		}
		return c.Rewards.Validate()
	}
	if c.Rewards != nil {
		return invalid
	}
	seen := map[int64]bool{}
	names := map[string]bool{}
	weightSum := 0.0
	for _, p := range c.Prizes {
		if p.RepeatWinDecayPercent != nil {
			rate := *p.RepeatWinDecayPercent
			if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 100 {
				return errors.New("奖项中奖后概率降低比例须为 0%～100%")
			}
			if rate > 0 && (c.DrawMode != "probability" || p.PrizeType == "") {
				return errors.New("概率降低仅支持按概率开奖的空投奖池")
			}
		}
		if (p.PrizeType == "") != (c.Prizes[0].PrizeType == "") {
			return errors.New("旧概率奖池和抽奖奖池不能混用")
		}
		if p.PrizeType != "" {
			if c.DrawMode == "probability" {
				if seen[p.ItemID] || p.Probability < 0 || p.Probability > 1000000 {
					return errors.New("道具不能重复，中奖概率须在 0%～100% 之间")
				}
				seen[p.ItemID] = true
			}
			if p.PrizeType != PrizeItem {
				return errors.New("空投只能投放道具")
			}
			weight := p.Weight
			if weight == 0 {
				weight = 1
			}
			weightSum += weight
			if math.IsInf(weightSum, 0) {
				return errors.New("奖品权重合计过大")
			}
			if p.Stock > 1000000 || names[p.Name] && p.Name != "" {
				return errors.New("奖品库存超过上限或名称重复")
			}
			names[p.Name] = true
			prize := Prize{Name: p.Name, PrizeType: p.PrizeType, ItemID: p.ItemID, Value: p.Value, Weight: p.Weight, Stock: p.Stock}
			if err := prize.Validate(); err != nil {
				return err
			}
			continue
		}
		if p.ItemID <= 0 || p.ItemID > 9007199254740991 || seen[p.ItemID] || p.Quantity < 1 || p.Quantity > 1000000 || p.Probability < 0 || p.Probability > 1000000 {
			return invalid
		}
		seen[p.ItemID] = true
	}
	return nil
}

func (c AirdropConfig) WinLimit() int {
	if c.MaxWinsPerUser == 0 {
		return 1
	}
	return c.MaxWinsPerUser
}

func (c AirdropConfig) CanSearch(draws int) bool {
	if c.MaxSearchesPerUser == 0 || draws < c.MaxSearchesPerUser {
		return true
	}
	if !c.AllowExtraSearch {
		return false
	}
	if c.ExtraSearchesPerUser == 0 {
		return true
	}
	return draws < c.MaxSearchesPerUser+c.ExtraSearchesPerUser
}

// Activity reuses the lottery's condition, visibility and blacklist rules.
func (c AirdropConfig) Activity() Activity {
	c.NormalizeEntryCosts()
	match := c.ConditionMatch
	if match == "" {
		match = MatchAll
	}
	return Activity{Name: c.Name, Description: c.Description, ConditionMatch: match, Conditions: c.Conditions, AutoBonusPercent: c.AutoBonusPercent, Visibility: NormalizeItemVisibility(c.Visibility), Blacklist: c.Blacklist}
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

// Every prize compares the same roll against its own threshold; list order wins ties.
func (c AirdropConfig) ProbabilityPrizeIndex(roll int, wins map[int64]int, remaining []int64) int {
	if roll < 0 || roll >= 1000000 {
		return -1
	}
	for i, prize := range c.Prizes {
		if remaining != nil && (i >= len(remaining) || remaining[i] <= 0) {
			continue
		}
		probability := prize.Probability
		rate := c.RepeatWinDecayPercent
		if prize.RepeatWinDecayPercent != nil {
			rate = *prize.RepeatWinDecayPercent
		}
		if rate > 0 && wins[prize.ItemID] > 0 {
			probability = int(float64(probability) * math.Pow(1-rate/100, float64(wins[prize.ItemID])))
		}
		if roll < probability {
			return i
		}
	}
	return -1
}

func (c AirdropConfig) Pick(roll int) *AirdropPrize {
	if index := c.ProbabilityPrizeIndex(roll, nil, nil); index >= 0 {
		prize := c.Prizes[index]
		return &prize
	}
	return nil
}
