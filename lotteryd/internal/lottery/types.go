// Package lottery contains the domain model and business logic of lotteryd.
package lottery

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Condition dimensions.
const (
	DimensionPointsSpend        = "points_spend"
	DimensionTokenUsage         = "token_usage"         // Token 消耗量
	DimensionActiveDays         = "activity_days"       // 活跃度
	DimensionRegisteredDays     = "registered_days"     // 注册时长
	DimensionHistoricalRecharge = "historical_recharge" // 历史累计充值（美元）
)

// Condition match modes for an activity.
const (
	MatchAll = "all" // AND：满足全部条件
	MatchAny = "any" // OR：满足任一条件
)

// Bonus modes of a condition.
const (
	BonusNone   = "none"   // 不加成
	BonusManual = "manual" // 手动输入百分比
	BonusAuto   = "auto"   // 系统自动叠加（按全局默认规则）
)

// Prize types.
const (
	PrizeRedeemCode   = "redeem_code" // 兑换码：中奖者自行兑换
	PrizeItem         = "item"
	PrizeEmberBalance = "ember_balance" // 从余烬回响奖池发放的余额
	PrizeBalance      = "balance"       // 余额：开奖时直接入账并备注
)

// Fulfillment states of a winner record.
const (
	FulfillmentPending = "pending"
	FulfillmentDone    = "done"
	FulfillmentFailed  = "failed"
)

// Activity 状态（派生）。
const (
	ActivityUpcoming  = "upcoming"  // 未到参与开始时间
	ActivityJoining   = "joining"   // 参与中
	ActivityDrawn     = "drawn"     // 已开奖
	ActivityFulfilled = "fulfilled" // 已开奖且发放完成
)

// ConditionDef 是一条可参与条件的定义。
type ConditionDef struct {
	Dimension  string `json:"dimension"`
	WindowDays int    `json:"window_days"`
	// Token 消耗量维度：
	//   Mode=per_day 时窗口内每天 total_tokens 都要 >= Threshold；
	//   Mode=total   时窗口内累计 >= Threshold。
	Mode string `json:"mode,omitempty"` // per_day | total
	// Threshold 也用于历史充值维度，表示累计充值金额门槛（美元，无时间窗口）。
	Threshold float64 `json:"threshold,omitempty"`
	// 活跃度维度：窗口内有用量（>= DailyMinTokens，默认 >0）的天数 >= MinActiveDays。
	MinActiveDays  int     `json:"min_active_days,omitempty"`
	DailyMinTokens float64 `json:"daily_min_tokens,omitempty"`
	// 注册时长维度：注册天数在 [MinRegisteredDays, MaxRegisteredDays] 内（0 = 该侧不设限）。
	// Min=0 且 Max=N → 新用户（注册 ≤ N 天）；Min=N → 老用户（注册满 N 天）。
	MinRegisteredDays int `json:"min_registered_days,omitempty"`
	MaxRegisteredDays int `json:"max_registered_days,omitempty"`
	// 概率加成：none / manual（BonusPercent）/ auto（系统按全局默认叠加）。
	BonusMode    string  `json:"bonus_mode"`
	BonusPercent float64 `json:"bonus_percent,omitempty"` // manual 模式：50 表示 +50%
}

func (c ConditionDef) validate() error {
	switch c.Dimension {
	case DimensionTokenUsage:
		if c.WindowDays <= 0 {
			return fmt.Errorf("token_usage: window_days must be > 0")
		}
		if c.Mode != "per_day" && c.Mode != "total" {
			return fmt.Errorf("token_usage: mode must be per_day or total")
		}
		if c.Threshold <= 0 {
			return fmt.Errorf("token_usage: threshold must be > 0")
		}
	case DimensionActiveDays:
		if c.WindowDays <= 0 {
			return fmt.Errorf("activity_days: window_days must be > 0")
		}
		if c.MinActiveDays <= 0 || c.MinActiveDays > c.WindowDays {
			return fmt.Errorf("activity_days: min_active_days must be within (0, window_days]")
		}
	case DimensionRegisteredDays:
		if c.MinRegisteredDays < 0 || c.MaxRegisteredDays < 0 {
			return fmt.Errorf("registered_days: bounds must be >= 0")
		}
		if c.MinRegisteredDays == 0 && c.MaxRegisteredDays == 0 {
			return fmt.Errorf("registered_days: at least one bound is required")
		}
		if c.MinRegisteredDays > 0 && c.MaxRegisteredDays > 0 && c.MinRegisteredDays > c.MaxRegisteredDays {
			return fmt.Errorf("registered_days: min_registered_days must be <= max_registered_days")
		}
	case DimensionPointsSpend:
		if math.IsNaN(c.Threshold) || math.IsInf(c.Threshold, 0) || c.Threshold < 1 || c.Threshold > 1000000000000 || math.Trunc(c.Threshold) != c.Threshold || c.BonusMode != BonusNone {
			return fmt.Errorf("积分使用须为 1～1000000000000 的整数，且不能配置概率加成")
		}
	case DimensionHistoricalRecharge:
		if c.Threshold <= 0 || math.IsNaN(c.Threshold) || math.IsInf(c.Threshold, 0) {
			return fmt.Errorf("historical_recharge: threshold must be a finite amount > 0")
		}
	default:
		return fmt.Errorf("unknown dimension %q", c.Dimension)
	}
	switch c.BonusMode {
	case BonusNone, BonusManual, BonusAuto:
	default:
		return fmt.Errorf("unknown bonus_mode %q", c.BonusMode)
	}
	if c.BonusMode == BonusManual && (c.BonusPercent < 0 || c.BonusPercent > 1000) {
		return fmt.Errorf("manual bonus_percent must be within [0, 1000]")
	}
	return nil
}

// Activity 一场抽奖活动。
type Activity struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	StartsAt        time.Time `json:"starts_at"`        // 参与开始时间
	DrawsAt         time.Time `json:"draws_at"`         // 开奖时间
	MaxParticipants int64     `json:"max_participants"` // 0 = 不限
	// ShowParticipantCount 为 false 时，用户侧响应不带参与人数。
	ShowParticipantCount bool      `json:"show_participant_count"`
	ConditionMatch       string    `json:"condition_match"`    // all | any
	AutoBonusPercent     float64   `json:"auto_bonus_percent"` // auto 加成默认百分比
	Status               string    `json:"status"`             // active | archived（管理员手动停用）
	DrawnAt              time.Time `json:"drawn_at"`           // 已开奖时间；零值 = 未开奖
	// 来源：日常定时抽奖配置 ID（0 = 手动创建）。
	DailyConfigID int64 `json:"daily_config_id,omitempty"`
	// RepeatGroup 共用参与组。定时场次创建时从日常配置抄下；手动场次由管理员直接填写。
	// 定时配置还在时，次数按配置当前的组名统计；否则用场次上的这个值。
	RepeatGroup string `json:"repeat_group,omitempty"`
	// RepeatPolicy 手动场次自己的重复策略。定时场次以所属日常配置为准，这里只是创建时的快照。
	RepeatPolicy string `json:"repeat_policy,omitempty"`
	// 用户侧可见性：全员可见，或仅 VisibleUsers 中的用户可见（管理员不受限）。
	// 新的可见范围用 Visibility。这两列仍随活动保存，列表过滤不再读它们。
	VisibleToAll bool    `json:"visible_to_all"`
	VisibleUsers []int64 `json:"visible_users,omitempty"`
	// Blacklist 仅在开奖时排除中奖，不影响可见性、参与资格或报名。
	Blacklist []string `json:"blacklist"`
	// Visibility 这一场对谁可见。未填写时按全部用户。
	Visibility Visibility `json:"visibility"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`

	Conditions []ConditionDef `json:"conditions"`
	Prizes     []Prize        `json:"prizes"`
}

func (a *Activity) ValidateConditions() error {
	if a.ConditionMatch != MatchAll && a.ConditionMatch != MatchAny {
		return fmt.Errorf("condition_match must be all or any")
	}
	if len(a.Conditions) > 100 || ParticipationPoints(a.Conditions) > 1000000000000 {
		return fmt.Errorf("参与条件或积分消耗超过上限")
	}
	for i, c := range a.Conditions {
		if err := c.validate(); err != nil {
			return fmt.Errorf("condition[%d]: %w", i, err)
		}
	}
	return nil
}

func (a *Activity) Validate() error {
	a.Blacklist = NormalizeBlacklist(a.Blacklist)
	if a.Name == "" {
		return fmt.Errorf("name is required")
	}
	if !a.StartsAt.Before(a.DrawsAt) {
		return fmt.Errorf("starts_at must be before draws_at")
	}
	if a.MaxParticipants < 0 {
		return fmt.Errorf("max_participants must be >= 0")
	}
	if err := a.ValidateConditions(); err != nil {
		return err
	}
	// 无可参与条件 = 任何登录用户均可参与，不做限制。
	if len(a.Prizes) == 0 {
		return fmt.Errorf("at least one prize is required")
	}
	seen := map[string]bool{}
	a.Visibility = NormalizeItemVisibility(a.Visibility)
	if err := a.Visibility.Validate(); err != nil {
		return err
	}
	for i, p := range a.Prizes {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("prize[%d]: %w", i, err)
		}
		if seen[p.Name] {
			return fmt.Errorf("prize[%d]: duplicate name %q", i, p.Name)
		}
		seen[p.Name] = true
	}
	return nil
}

// Phase 返回活动当前所处阶段（相对 now）。
func (a *Activity) Phase(now time.Time) string {
	if !a.DrawnAt.IsZero() {
		if a.allFulfilled() {
			return ActivityFulfilled
		}
		return ActivityDrawn
	}
	if now.Before(a.StartsAt) {
		return ActivityUpcoming
	}
	return ActivityJoining
}

func (a *Activity) allFulfilled() bool {
	for _, p := range a.Prizes {
		if p.GrantedCount < p.Stock {
			return false
		}
	}
	return len(a.Prizes) > 0
}

// Prize 奖池中的一项奖品。
type Prize struct {
	CoverAsset   string  `json:"cover_asset,omitempty"`
	ItemID       int64   `json:"item_id,omitempty"`
	ID           int64   `json:"id"`
	ActivityID   int64   `json:"activity_id,omitempty"`
	Name         string  `json:"name"`
	PrizeType    string  `json:"prize_type"` // redeem_code | balance
	Value        float64 `json:"value"`      // 面额
	Weight       float64 `json:"weight"`     // 相对概率权重；0 表示未设置（随机均等）
	Stock        int64   `json:"stock"`
	GrantedCount int64   `json:"granted_count"`
	// Codes 预存的兑换码池（仅 redeem_code）：管理员录入，开奖时按序发放；
	// 为空时回退为调用主服务实时生成。
	Codes []string `json:"codes,omitempty"`
}

func (p Prize) Validate() error {
	if p.Name == "" && p.PrizeType != PrizeItem {
		return fmt.Errorf("name is required")
	}
	if p.PrizeType != PrizeRedeemCode && p.PrizeType != PrizeBalance && p.PrizeType != PrizeEmberBalance && p.PrizeType != PrizeItem {
		return fmt.Errorf("unsupported prize_type")
	}
	if math.IsNaN(p.Value) || math.IsInf(p.Value, 0) || p.Value <= 0 {
		return fmt.Errorf("value must be > 0")
	}
	if p.PrizeType == PrizeEmberBalance && (p.Value > 999999999999 || math.Round(p.Value*100)/100 != p.Value) {
		return fmt.Errorf("余烬奖池金额最多保留两位小数")
	}
	if p.PrizeType == PrizeItem && (p.ItemID <= 0 || p.ItemID > 9007199254740991 || p.Value > 1000000 || math.Trunc(p.Value) != p.Value) {
		return fmt.Errorf("请选择道具，数量须为 1～1000000 的整数")
	}
	if math.IsNaN(p.Weight) || math.IsInf(p.Weight, 0) || p.Weight < 0 {
		return fmt.Errorf("weight must be >= 0 (0 = equal chance)")
	}
	if p.Stock <= 0 {
		return fmt.Errorf("stock must be > 0")
	}
	return nil
}

// EffectiveWeight 未设权重按 1（随机均等）。
func (p Prize) EffectiveWeight() float64 {
	if p.Weight > 0 {
		return p.Weight
	}
	return 1
}

// Participant 一名参与者。
type Participant struct {
	ID         int64     `json:"id"`
	ActivityID int64     `json:"activity_id"`
	UserID     int64     `json:"user_id"`
	Email      string    `json:"email"`
	Weight     float64   `json:"weight"`
	JoinedAt   time.Time `json:"joined_at"`
}

// Winner 一条中奖记录。
type Winner struct {
	GrantID      int64     `json:"grant_id,omitempty"`
	ItemID       int64     `json:"item_id,omitempty"`
	ID           int64     `json:"id"`
	ActivityID   int64     `json:"activity_id"`
	ActivityName string    `json:"activity_name,omitempty"`
	UserID       int64     `json:"user_id"`
	Email        string    `json:"email"` // 原始邮箱；对外输出一律走 MaskEmail
	PrizeID      int64     `json:"prize_id"`
	PrizeName    string    `json:"prize_name"`
	PrizeType    string    `json:"prize_type"`
	Value        float64   `json:"value"`
	Fulfillment  string    `json:"fulfillment"`
	RedeemCode   string    `json:"redeem_code,omitempty"`
	Note         string    `json:"note,omitempty"`
	Error        string    `json:"error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// DailyToken 某用户某天的总 token 消耗。
type DailyToken struct {
	Date        string  `json:"date"` // YYYY-MM-DD
	UserID      int64   `json:"user_id"`
	Email       string  `json:"email"`
	TotalTokens float64 `json:"total_tokens"`
}

// UserUsage 评估条件所需的用户用量视图。
type UserUsage struct {
	PointsBalance *int64
	UserID        int64
	Email         string
	// Daily 按日期升序的每日总 token。
	Daily []DailyToken
	// RegisteredAt 账号注册时间（来自主服务；未知为 nil，注册时长条件将不满足）。
	RegisteredAt *time.Time
	// TotalRecharged 来自主服务余额历史的累计充值汇总；nil 表示尚未获取。
	TotalRecharged *float64
}

// conditionJSON 序列化 ConditionDef 存库。
func conditionJSON(c ConditionDef) (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func conditionFromJSON(s string) (ConditionDef, error) {
	var c ConditionDef
	if err := json.Unmarshal([]byte(s), &c); err != nil {
		return ConditionDef{}, err
	}
	return c, nil
}

// MaskEmail 邮箱脱敏：a***@domain.com；本地部分保留首字符，域保留完整。
func MaskEmail(email string) string {
	at := -1
	for i := 0; i < len(email); i++ {
		if email[i] == '@' {
			at = i
			break
		}
	}
	if at <= 0 {
		return "***"
	}
	local := email[:at]
	domain := email[at:]
	prefix := local[:1]
	// 多字节字符按 rune 截断，避免切出半个字符。
	r := []rune(local)
	if len(r) > 0 {
		prefix = string(r[0])
	}
	return prefix + "***" + domain
}

// MaskSecret 密钥脱敏：保留首尾各 4 位，过短全打码。
func MaskSecret(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:6] + "****" + s[len(s)-4:]
}

// 用户侧显隐模式。
const (
	VisibilityAll      = "all"      // 全部用户可见
	VisibilityPartial  = "partial"  // 部分用户可见（按邮箱白名单）
	VisibilityEligible = "eligible" // 仅符合参与条件的用户可见
)

// 重复参与策略。日常定时配置和手动场次都用这组值。
// 组名为空时「系列」只含本配置或本场；RepeatGroup 相同的配置和手动场次算同一个系列。
const (
	RepeatUnlimited = "unlimited" // 每期独立（默认）
	RepeatJoinOnce  = "join_once" // 该系列限参与一次
	RepeatWinOnce   = "win_once"  // 该系列中奖后不能再参与
)

// ErrRepeatGroupTooLong 共用参与组名称超过 64 个字符。
var ErrRepeatGroupTooLong = errors.New("共用参与组名称最多 64 个字符")

// NormalizeRepeatGroup 去掉组名首尾空白。空字符串表示不与其他配置共用次数。
func NormalizeRepeatGroup(s string) string {
	return strings.TrimSpace(s)
}

// ErrUnknownRepeatPolicy 重复参与策略不是 unlimited / join_once / win_once。
var ErrUnknownRepeatPolicy = errors.New("重复参与策略无效")

// NormalizeRepeatPolicy 把空策略当成 unlimited，并拒绝未知值。
func NormalizeRepeatPolicy(s string) (string, error) {
	switch strings.TrimSpace(s) {
	case "", RepeatUnlimited:
		return RepeatUnlimited, nil
	case RepeatJoinOnce, RepeatWinOnce:
		return strings.TrimSpace(s), nil
	default:
		return "", ErrUnknownRepeatPolicy
	}
}

// ErrBadVisibility 可见范围不是 all、partial 或 eligible。
var ErrBadVisibility = errors.New("visibility mode must be all, partial, or eligible")

// Visibility 一场活动、一条定时配置或一条任务的可见范围。
type Visibility struct {
	Mode          string   `json:"mode"`           // all | partial | eligible
	AllowedEmails []string `json:"allowed_emails"` // partial 模式下的邮箱白名单
}

// NormalizeItemVisibility 把空模式当成全部用户，并清掉空白邮箱。未知模式保留，交给 Validate 拒绝。
func NormalizeItemVisibility(v Visibility) Visibility {
	switch strings.TrimSpace(v.Mode) {
	case "", VisibilityAll:
		v.Mode = VisibilityAll
	case VisibilityPartial, VisibilityEligible:
		v.Mode = strings.TrimSpace(v.Mode)
	default:
		v.Mode = strings.TrimSpace(v.Mode)
	}
	cleaned := make([]string, 0, len(v.AllowedEmails))
	for _, email := range v.AllowedEmails {
		email = strings.TrimSpace(email)
		if email != "" {
			cleaned = append(cleaned, email)
		}
	}
	v.AllowedEmails = cleaned
	return v
}

// ShowsTo 判断非管理员用户是否看得到这一项。
// eligibleShown 为真表示这个用户符合参与条件，或已经参与、中奖、拿到过奖励。
func (v Visibility) ShowsTo(email string, eligibleShown bool) bool {
	switch strings.TrimSpace(v.Mode) {
	case "", VisibilityAll:
		return true
	case VisibilityPartial:
		return v.IsEmailAllowed(email)
	case VisibilityEligible:
		return eligibleShown
	default:
		return false
	}
}

// DailyConfig 日常定时抽奖配置：调度器每天到达 StartTime 后自动创建一场活动。
type DailyConfig struct {
	Blacklist []string `json:"blacklist"`
	ID        int64    `json:"id"`
	Enabled   bool     `json:"enabled"`
	// 重复参与策略：unlimited 每期独立 / join_once 该系列限参与一次 / win_once 该系列中奖后不能再参与。
	RepeatPolicy string `json:"repeat_policy"`
	// RepeatGroup 共用参与组。相同非空组名的配置共用上面的次数；空则只统计本配置。
	RepeatGroup string `json:"repeat_group,omitempty"`
	// SkipDate 手动关闭场次时记录的跳过日期（该日期不再自动补建）。
	SkipDate        string  `json:"skip_date,omitempty"`
	StartTime       string  `json:"start_time"`     // 每日开启时刻，"HH:MM"（北京时间）
	DurationHours   float64 `json:"duration_hours"` // 开奖时刻 = 开启 + 时长（小时）
	Name            string  `json:"name"`
	Description     string  `json:"description,omitempty"`
	MaxParticipants int64   `json:"max_participants"` // 0 = 不限
	// ShowParticipantCount 为 true 时，该配置生成的场次向用户下发参与人数。
	// 缺省（旧配置没有该字段）为 false：不显示。
	ShowParticipantCount bool `json:"show_participant_count"`
	// Visibility 这条定时配置生成的场次对谁可见。未填写时按全部用户。
	Visibility Visibility `json:"visibility"`
	// Notify 为 true 且 NotifyStages 为空（旧配置）时，四个阶段都发送。
	// NotifyStages 非 nil 时只发送勾选的阶段，空列表表示不发送。
	Notify           bool           `json:"notify"`
	NotifyStages     []string       `json:"notify_stages,omitempty"`
	NotifyChannels   []string       `json:"notify_channels"`
	ConditionMatch   string         `json:"condition_match"` // all | any
	AutoBonusPercent float64        `json:"auto_bonus_percent"`
	Conditions       []ConditionDef `json:"conditions"`
	Prizes           []PrizeSpec    `json:"prizes"`
}

// PrizeSpec 日常活动配置里的奖品（无 ID，创建活动时落库生成）。
type PrizeSpec struct {
	ItemID    int64    `json:"item_id,omitempty"`
	Name      string   `json:"name"`
	PrizeType string   `json:"prize_type"` // balance | redeem_code
	Value     float64  `json:"value"`
	Weight    float64  `json:"weight"`
	Stock     int64    `json:"stock"`
	Codes     []string `json:"codes,omitempty"`
}

// ShowsParticipants 报告该配置生成的场次是否向用户下发参与人数。
// 未写入该字段的旧配置按不显示处理。
func (c DailyConfig) ShowsParticipants() bool {
	return c.ShowParticipantCount
}

// ValidateRepeatGroup 校验共用参与组名称长度。停用中的配置也要过这一关。
func (c DailyConfig) ValidateRepeatGroup() error {
	if len([]rune(NormalizeRepeatGroup(c.RepeatGroup))) > 64 {
		return ErrRepeatGroupTooLong
	}
	return nil
}

// Validate 校验日常配置。
func (c DailyConfig) Validate() error {
	if err := c.ValidateRepeatGroup(); err != nil {
		return err
	}
	if err := NormalizeItemVisibility(c.Visibility).Validate(); err != nil {
		return err
	}
	if !c.Enabled {
		return nil
	}
	if c.Name == "" {
		return fmt.Errorf("daily: name is required")
	}
	if len(c.Prizes) == 0 {
		return fmt.Errorf("daily: at least one prize is required")
	}
	if c.DurationHours <= 0 {
		return fmt.Errorf("daily: duration_hours must be > 0")
	}
	for _, p := range c.Prizes {
		if err := (Prize{Name: p.Name, PrizeType: p.PrizeType, ItemID: p.ItemID, Value: p.Value, Weight: p.Weight, Stock: p.Stock}).Validate(); err != nil {
			return err
		}
	}
	if len(c.Conditions) > 100 || ParticipationPoints(c.Conditions) > 1000000000000 {
		return fmt.Errorf("参与条件或积分消耗超过上限")
	}
	for _, cond := range c.Conditions {
		if err := cond.validate(); err != nil {
			return err
		}
	}
	switch c.RepeatPolicy {
	case "", RepeatUnlimited, RepeatJoinOnce, RepeatWinOnce:
	default:
		return fmt.Errorf("unknown repeat_policy %q", c.RepeatPolicy)
	}
	return nil
}

// MarshalJSON 保证 allowed_emails 始终输出数组（nil 切片输出 [] 而非 null），
// 避免前端模板对 null 读 .length 抛错。
func (v Visibility) MarshalJSON() ([]byte, error) {
	type alias struct {
		Mode          string   `json:"mode"`
		AllowedEmails []string `json:"allowed_emails"`
	}
	emails := v.AllowedEmails
	if emails == nil {
		emails = []string{}
	}
	return json.Marshal(alias{Mode: v.Mode, AllowedEmails: emails})
}

func (v Visibility) Validate() error {
	switch v.Mode {
	case VisibilityAll, VisibilityPartial, VisibilityEligible:
		return nil
	default:
		return ErrBadVisibility
	}
}

// IsEmailAllowed 判断邮箱是否在白名单内（不区分大小写）。
func (v Visibility) IsEmailAllowed(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	for _, allowed := range v.AllowedEmails {
		if strings.ToLower(strings.TrimSpace(allowed)) == email {
			return true
		}
	}
	return false
}

// NormalizeBlacklist trims, deduplicates and folds email addresses.
func NormalizeBlacklist(emails []string) []string {
	out := make([]string, 0, len(emails))
	seen := map[string]bool{}
	for _, email := range emails {
		email = strings.ToLower(strings.TrimSpace(email))
		if email != "" && !seen[email] {
			out = append(out, email)
			seen[email] = true
		}
	}
	return out
}

func (a *Activity) IsBlacklisted(email string) bool {
	email = strings.TrimSpace(email)
	for _, blocked := range a.Blacklist {
		if strings.EqualFold(strings.TrimSpace(blocked), email) {
			return true
		}
	}
	return false
}
