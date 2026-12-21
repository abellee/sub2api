package service

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/cost-guard-sdk/costguard"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/google/uuid"
)

// InflightBalanceReservationCache 余额在途预留的缓存能力（可选）。
// BillingCache 的 Redis 实现同时实现此接口；未实现时在途预留自动关闭（fail-open）。
type InflightBalanceReservationCache interface {
	// ReserveInflightBalance 原子地：清理过期预留；若用户已有在途预留且
	// 可用余额不足 1 或无法覆盖 amount 则拒绝；否则登记 requestID 的预留（ttl 后自动失效）。
	// 返回是否放行以及登记前的在途合计。
	ReserveInflightBalance(ctx context.Context, userID int64, requestID string, amount, balance float64, ttl time.Duration) (bool, float64, error)
	// ReleaseInflightBalance 释放 requestID 的预留（幂等）。
	ReleaseInflightBalance(ctx context.Context, userID int64, requestID string) error
}

// InflightScopeReservationCache 订阅 / API Key 维度在途预留的缓存能力（可选），用于扣费前即可确定金额的费用；
// 未实现时这两个维度不登记预留（fail-open），准入仍按库中用量校验。
type InflightScopeReservationCache interface {
	// ReserveInflightScope 原子地清理 scope 下的过期预留并登记 requestID 的预留（ttl 后自动失效），
	// 返回登记前该 scope 下其他在途预留的合计。
	ReserveInflightScope(ctx context.Context, scope, requestID string, amount float64, ttl time.Duration) (float64, error)
	// ReleaseInflightScope 释放 scope 下 requestID 的预留（幂等）。
	ReleaseInflightScope(ctx context.Context, scope, requestID string) error
}

// InflightBalanceReservationRenewer 可选：续期仍存活的预留（流式长请求期间防止 TTL 过期）。
type InflightBalanceReservationRenewer interface {
	// RenewInflightBalance 若 requestID 仍存在则把其过期时间推迟到 now+ttl；返回是否仍存在。
	RenewInflightBalance(ctx context.Context, userID int64, requestID string, ttl time.Duration) (bool, error)
}

const (
	defaultInflightReservationTTL          = 15 * time.Minute
	defaultInflightDefaultMaxTokens        = 8192
	defaultInflightMultiTurnMaxInputTokens = 200000
	inflightReservationReleaseTimeout      = 2 * time.Second
	inflightReservationReserveTimeout      = 2 * time.Second
	inflightReservationRenewTimeout        = 2 * time.Second
	inflightInputBytesPerTokenEstimate     = 4
	tokenEstimateToleranceUSD              = 1.0
	inflightUnpricedLogInterval            = time.Minute
)

// InflightReservation 一次请求的在途预留句柄。
//
// 生命周期（引用计数，归零时释放一次）：
//   - 创建时持有 1 个「handler」引用，并启动续期协程（每 ttl/3 续期一次）。
//   - handler 提交计费任务时通过 Acquire 再取一个引用，由计费任务在余额缓存
//     实际扣减之后归还（任务被丢弃时由提交方立即归还）。
//   - handler 返回时调用 HandlerDone：停止续期并归还 handler 引用。
//
// 在系统设置的最长预占时间内，预留保持到「handler 结束 且 所有计费任务已完成扣减」，
// 从而消除「handler 已返回、异步计费尚未落地」窗口内的透支。handler 结束后
// 不再续期，所以最长持有时间受 TTL 约束（计费任务卡死时预留自动过期）。
// 所有方法对 nil 接收者安全。
type InflightReservation struct {
	// cache 为 nil 表示未登记余额维度的预留。
	cache     InflightBalanceReservationCache
	userID    int64
	requestID string
	amount    float64
	ttl       time.Duration
	deadline  time.Time
	// scopes 是同一金额在订阅 / API Key 维度登记的预留（与余额维度共用 requestID），不续期。
	scopeCache InflightScopeReservationCache
	scopes     []string

	refs        atomic.Int64
	releaseOnce sync.Once
	stopOnce    sync.Once
	closeOnce   sync.Once
	asyncOnce   sync.Once
	stopRenew   chan struct{}
	renewDone   chan struct{}
}

// Amount 预留金额。
func (r *InflightReservation) Amount() float64 {
	if r == nil {
		return 0
	}
	return r.amount
}

// Acquire 为一个异步计费任务增加引用；返回的 done 幂等，必须在任务结束（或被丢弃）时调用。
// 预留已释放时返回 no-op。
func (r *InflightReservation) Acquire() func() {
	if r == nil {
		return noopRelease
	}
	for {
		cur := r.refs.Load()
		if cur <= 0 {
			return noopRelease
		}
		if r.refs.CompareAndSwap(cur, cur+1) {
			break
		}
	}
	var once sync.Once
	return func() { once.Do(r.decRef) }
}

// HandlerDone handler 结束：停止续期并归还 handler 引用（幂等）。
func (r *InflightReservation) HandlerDone() {
	if r == nil {
		return
	}
	r.stopOnce.Do(func() {
		r.stopRenewal()
		r.decRef()
	})
}

// KeepForAsync hands ownership to the signed media completion callback.
// A lost callback can hold the balance only until the original request deadline.
func (r *InflightReservation) KeepForAsync() string {
	if r == nil || r.cache == nil {
		return ""
	}
	r.asyncOnce.Do(func() {
		r.Acquire()
		r.stopRenewal()
		remaining := time.Until(r.deadline)
		if renewer, ok := r.cache.(InflightBalanceReservationRenewer); ok && r.stopRenew != nil && remaining > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), inflightReservationRenewTimeout)
			defer cancel()
			if _, err := renewer.RenewInflightBalance(ctx, r.userID, r.requestID, remaining); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: async reservation extension failed for user %d: %v", r.userID, err)
			}
		}
	})
	return r.requestID
}

// ReleaseAsyncInflight also works after a main-site restart and after precheck is disabled.
func (s *BillingCacheService) ReleaseAsyncInflight(ctx context.Context, userID int64, requestID string) error {
	if s == nil || requestID == "" || userID <= 0 {
		return nil
	}
	if _, err := uuid.Parse(requestID); err != nil {
		return err
	}
	cache, ok := s.cache.(InflightBalanceReservationCache)
	if !ok {
		return nil
	}
	return cache.ReleaseInflightBalance(ctx, userID, requestID)
}

// Release 立即释放预留（幂等），不论引用计数。
func (r *InflightReservation) Release() {
	if r == nil {
		return
	}
	r.stopRenewal()
	r.releaseOnce.Do(func() {
		r.refs.Store(0)
		relCtx, relCancel := context.WithTimeout(context.Background(), inflightReservationReleaseTimeout)
		defer relCancel()
		if r.cache != nil {
			if err := r.cache.ReleaseInflightBalance(relCtx, r.userID, r.requestID); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation release failed for user %d (expires by ttl): %v", r.userID, err)
			}
		}
		for _, scope := range r.scopes {
			if err := r.scopeCache.ReleaseInflightScope(relCtx, scope, r.requestID); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation release failed for %s (expires by ttl): %v", scope, err)
			}
		}
	})
}

func (r *InflightReservation) decRef() {
	if r.refs.Add(-1) <= 0 {
		r.Release()
	}
}

func (r *InflightReservation) stopRenewal() {
	if r.stopRenew == nil {
		return
	}
	r.closeOnce.Do(func() { close(r.stopRenew) })
	<-r.renewDone
}

func (r *InflightReservation) startRenewal(renewer InflightBalanceReservationRenewer) {
	interval := r.ttl / 3
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	r.stopRenew = make(chan struct{})
	r.renewDone = make(chan struct{})
	go func() {
		defer close(r.renewDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-r.stopRenew:
				return
			case <-ticker.C:
				remaining := time.Until(r.deadline)
				if remaining <= 0 {
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), inflightReservationRenewTimeout)
				alive, err := renewer.RenewInflightBalance(ctx, r.userID, r.requestID, min(r.ttl, remaining))
				cancel()
				if err != nil {
					logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation renew failed for user %d: %v", r.userID, err)
					continue
				}
				if !alive || remaining <= r.ttl {
					return
				}
			}
		}
	}()
}

type inflightReservationCtxKey struct{}

// WithInflightReservation 把预留句柄挂到 context 上，供计费任务提交时交接。
func WithInflightReservation(ctx context.Context, r *InflightReservation) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, inflightReservationCtxKey{}, r)
}

// InflightReservationFromContext 读取 context 中的预留句柄（可能为 nil）。
func InflightReservationFromContext(ctx context.Context) *InflightReservation {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(inflightReservationCtxKey{}).(*InflightReservation)
	return r
}

func noopRelease() {}

func (s *BillingCacheService) inflightReservationConfig() (config.InflightReservationConfig, bool) {
	if s == nil || s.cfg == nil {
		return config.InflightReservationConfig{}, false
	}
	cfg := s.cfg.Billing.InflightReservation
	if (!cfg.Enabled && !CostGuardEnabled()) || s.cfg.RunMode == config.RunModeSimple {
		return cfg, false
	}
	return cfg, true
}

// InflightReservationEnabled 是否启用余额在途预留。
func (s *BillingCacheService) InflightReservationEnabled() bool {
	_, ok := s.inflightReservationConfig()
	return ok
}

// TokenReservationEnabled 普通文本预占只受原版开关控制。
func (s *BillingCacheService) TokenReservationEnabled() bool {
	return s != nil && s.cfg != nil && s.cfg.RunMode != config.RunModeSimple && s.cfg.Billing.InflightReservation.Enabled
}

// CostGuardAvailable reports whether request estimation is initialized.
func (s *BillingCacheService) CostGuardAvailable() bool {
	return s != nil && s.cfg != nil && s.cfg.RunMode != config.RunModeSimple && costGuardAvailable()
}

// InflightReservationFailClosedOnUnpriced 无法估算费用时是否拒绝请求（默认 false = fail-open）。
func (s *BillingCacheService) InflightReservationFailClosedOnUnpriced() bool {
	cfg, ok := s.inflightReservationConfig()
	return ok && cfg.FailClosedOnUnpriced
}

// ReserveInflightBalance 简化封装：返回释放函数，不续期、不做计费交接（预留最长存活 TTL）。
func (s *BillingCacheService) ReserveInflightBalance(ctx context.Context, user *User, group *Group, subscription *UserSubscription, estimate float64) (func(), error) {
	r, err := s.reserveInflight(ctx, user, group, subscription, estimate, inflightOptions{capped: true})
	if err != nil {
		return noopRelease, err
	}
	if r == nil {
		return noopRelease, nil
	}
	return r.Release, nil
}

// ReserveInflight 在余额模式下为本次请求登记在途预留。
//
// 必须在 CheckBillingEligibility 通过后调用。返回的句柄可能为 nil（未预留）；
// 调用方须在 handler 结束时调用 HandlerDone（nil 安全）。
//
// 以下情况直接放行且不登记预留（fail-open，保持旧行为）：
// 开关关闭 / 简易模式 / 订阅模式 / estimate <= 0 / 缓存不支持 / 余额读取失败 / Redis 执行失败。
func (s *BillingCacheService) ReserveInflight(ctx context.Context, user *User, group *Group, subscription *UserSubscription, estimate float64) (*InflightReservation, error) {
	// Fixed fees must reserve their full amount, including long videos and multiple images.
	return s.reserveInflight(ctx, user, group, subscription, estimate, inflightOptions{renew: true})
}

// inflightSubscriptionScope / inflightAPIKeyScope 是订阅 / API Key 维度在途预留的 scope 名。
func inflightSubscriptionScope(subscriptionID int64) string {
	return "sub:" + strconv.FormatInt(subscriptionID, 10)
}

func inflightAPIKeyScope(apiKeyID int64) string {
	return "apikey:" + strconv.FormatInt(apiKeyID, 10)
}

// reserveInflightScope 在 scope 维度为 amount 登记在途预留并挂到 res 上（res 为 nil 时新建句柄），
// 返回句柄与登记前该 scope 下其他在途预留的合计。开关关闭 / 缓存不支持 / Redis 执行失败时不登记（fail-open），合计按 0。
func (s *BillingCacheService) reserveInflightScope(ctx context.Context, res *InflightReservation, userID int64, scope string, amount float64) (*InflightReservation, float64) {
	cfg, ok := s.inflightReservationConfig()
	if !ok {
		return res, 0
	}
	sc, ok := s.cache.(InflightScopeReservationCache)
	if !ok || sc == nil {
		return res, 0
	}
	if res == nil {
		ttl := defaultInflightReservationTTL
		if cfg.TTLSeconds > 0 {
			ttl = time.Duration(cfg.TTLSeconds) * time.Second
		}
		res = &InflightReservation{userID: userID, requestID: uuid.NewString(), amount: amount, ttl: ttl}
		res.refs.Store(1)
	}
	reserveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inflightReservationReserveTimeout)
	pending, err := sc.ReserveInflightScope(reserveCtx, scope, res.requestID, amount, res.ttl)
	cancel()
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation failed for %s (fail-open): %v", scope, err)
		return res, 0
	}
	res.scopeCache = sc
	res.scopes = append(res.scopes, scope)
	return res, pending
}

type inflightOptions struct {
	renew  bool
	capped bool
	token  bool // 普通文本允许单笔估价误差，固定费用仍须全额覆盖。
}

// ReserveTokenInflight 使用未截断的预估费用检查单笔余额，无报价时只登记在途请求数。
func (s *BillingCacheService) ReserveTokenInflight(ctx context.Context, user *User, estimate float64) (*InflightReservation, error) {
	return s.reserveInflight(ctx, user, nil, nil, estimate, inflightOptions{renew: true, capped: true, token: true})
}

func (s *BillingCacheService) reserveInflight(ctx context.Context, user *User, group *Group, subscription *UserSubscription, estimate float64, opts inflightOptions) (*InflightReservation, error) {
	cfg, ok := s.inflightReservationConfig()
	if !ok || user == nil {
		return nil, nil
	}
	if group != nil && group.IsSubscriptionType() && subscription != nil {
		return nil, nil
	}
	costGuardEstimate := estimate
	if opts.capped && cfg.MaxReservationUSD > 0 && estimate > cfg.MaxReservationUSD {
		estimate = cfg.MaxReservationUSD
	}
	if !validCost(estimate) && !(opts.token && estimate == 0) {
		return nil, nil
	}
	rc, ok := s.cache.(InflightBalanceReservationCache)
	if !ok || rc == nil {
		return nil, nil
	}

	balance, err := s.GetUserBalance(ctx, user.ID)
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation balance read failed for user %d (fail-open): %v", user.ID, err)
		return nil, nil
	}
	// fork(cost-guard): reuse the balance already loaded for this request.
	if opts.token {
		// 上一笔可能刚结算，仍须满足钱包的实际余额门槛。
		if s.balanceBelowEligibilityThreshold(balance) {
			return nil, ErrInsufficientBalance
		}
		// 单笔允许 1 元估价误差。并发仍由 Redis 按扣除已有预留后的余额判断。
		if costGuardEstimate > balance+tokenEstimateToleranceUSD {
			return nil, CostGuardRejection()
		}
	} else if costGuardRejects(balance, costGuardEstimate) {
		return nil, CostGuardRejection()
	}

	ttl := defaultInflightReservationTTL
	if cfg.TTLSeconds > 0 {
		ttl = time.Duration(cfg.TTLSeconds) * time.Second
	}
	limit := balanceReservationTimeout()
	deadline := time.Now().Add(limit)
	requestID := uuid.NewString()
	reserveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inflightReservationReserveTimeout)
	allowed, inflight, err := rc.ReserveInflightBalance(reserveCtx, user.ID, requestID, estimate, balance, min(ttl, limit))
	cancel()
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation failed for user %d (fail-open): %v", user.ID, err)
		return nil, nil
	}
	if !allowed {
		if opts.token || balance-inflight >= estimate {
			return nil, ErrInflightBalanceBusy
		}
		logger.LegacyPrintf("service.billing_cache", "inflight reservation rejected: user=%d balance=%.6f inflight=%.6f estimate=%.6f", user.ID, balance, inflight, estimate)
		return nil, CostGuardRejection()
	}

	r := &InflightReservation{cache: rc, userID: user.ID, requestID: requestID, amount: estimate, ttl: ttl, deadline: deadline}
	r.refs.Store(1)
	if renewer, ok := s.cache.(InflightBalanceReservationRenewer); opts.renew && ttl < limit && ok && renewer != nil {
		r.startRenewal(renewer)
	}
	return r, nil
}

// ============================================
// 费用估算
// ============================================

// InflightEstimateKind 估算口径。
type InflightEstimateKind int

const (
	// InflightEstimateToken 文本/对话类：输入估算 + 输出上限（按次渠道定价时按次计）。
	InflightEstimateToken InflightEstimateKind = iota
	// InflightEstimateImage 图片生成：按张计（取所有尺寸档最高单价）。
	InflightEstimateImage
	// InflightEstimatePerRequest 按次类（独立搜索等）：仅按渠道/分组按次价与搜索附加费，不做 token 估算。
	InflightEstimatePerRequest
	// InflightEstimateVideo 视频生成：按秒 × 条数（分组/模型视频价）。
	InflightEstimateVideo
	// InflightEstimateAudio 语音（tts/stt/realtime）：按 AudioMode/AudioUnits 计。
	InflightEstimateAudio
)

// TokenHoldEstimate 在解析固定价的同一轮收集普通文本预占，避免重复查价。
// 无报价时 Amount 为零，低余额用户仍只允许一笔在途请求。
type TokenHoldEstimate struct {
	Metered bool
	Amount  float64
}

// InflightEstimateRequest 单请求估算输入。
type InflightEstimateRequest struct {
	Model     string
	BodyBytes int
	// 普通文本预占只用 BodyBytes，不解析 Body。
	Body        []byte
	inputTokens *int
	tokenPriced *bool
	MaxTokens   int
	Kind        InflightEstimateKind
	// FixedOnly 只直接返回固定费用。TokenHold 记录文本单笔检查与并发预占共用的估值。
	FixedOnly bool
	TokenHold *TokenHoldEstimate
	ImageSize string
	// Turns 多轮服务端循环（如 video_read）的最大推理轮次数；<=1 表示普通单轮。
	Turns int
	// ExtraTurnBodyBytes 后续轮次（turn >= 1）附加的帧/工具上下文预算字节数。
	ExtraTurnBodyBytes int
	// ServiceTier 请求声明的服务层级（如 priority / fast），用于在多轮估算中保守计入高阶层倍率。
	ServiceTier string
	// ReasoningEffort 请求声明的推理强度，用于保守计入等级倍率。
	ReasoningEffort string
	// Units 按次/按张数量（<=0 视为 1）。
	Units int
	// SearchCalls 叠加的搜索次数（按分组 search_price_per_1k 计）。
	SearchCalls int
	// 视频：分辨率与时长（秒）。
	VideoResolution      string
	VideoDurationSeconds int
	// 音频：模式（tts/stt/realtime）与计量单位（百万字符/小时/分钟）。
	AudioMode  string
	AudioUnits float64
}

// inflightEstimateDeps 两种网关 service 共用的估算依赖。
type inflightEstimateDeps struct {
	cfg            *config.Config
	billing        *BillingService
	resolver       *ModelPricingResolver
	resolveMapping func(ctx context.Context, groupID int64, model string) ChannelMappingResult
	userGroupRate  func(ctx context.Context, userID, groupID int64, groupDefault float64) float64
	// accountMappedModels 返回调度器可选账号对 model 的账号级映射结果（去重，不含 model 本身）。
	// 准入时账号尚未选定，计费侧 billableModelWithFallback 会回退到实际转发模型（UpstreamModel，
	// 即账号映射后的模型），因此这里取所有候选映射模型的最高估算。
	// 仅在首选/渠道候选均无法定价（或 composite 分组）时才调用；实现只读调度器快照，
	// 不在请求路径上直接查库，也不按模型名缓存（内存不随请求模型名增长）。
	accountMappedModels func(ctx context.Context, apiKey *APIKey, model string) []string
}

// inflightSnapshotLister 调度器快照读取（与账号选择同源：Redis 快照，未命中时由快照服务自身回源并回填）。
type inflightSnapshotLister func(ctx context.Context, groupID *int64, platform string, hasForcePlatform bool) ([]Account, error)

// inflightAccountMappedModelsFromSnapshot 基于调度器快照在内存中匹配账号级映射（支持通配规则）。
// resolvePlatform 返回可能携带 composite 池决策的 ctx 及目标平台；无分组 API Key 使用调度器的未分组账号池（groupID=nil）。
func inflightAccountMappedModelsFromSnapshot(list inflightSnapshotLister, resolvePlatform func(ctx context.Context, apiKey *APIKey, model string) (context.Context, string, bool, bool)) func(ctx context.Context, apiKey *APIKey, model string) []string {
	if list == nil || resolvePlatform == nil {
		return nil
	}
	return func(ctx context.Context, apiKey *APIKey, model string) []string {
		model = strings.TrimSpace(model)
		if apiKey == nil || model == "" {
			return nil
		}
		resolvedCtx, platform, forced, ok := resolvePlatform(ctx, apiKey, model)
		if !ok || platform == "" {
			return nil
		}
		accounts, err := list(resolvedCtx, apiKey.GroupID, platform, forced)
		if err != nil {
			return nil
		}
		return accountMappedModelsFrom(accounts, model)
	}
}

func accountMappedModelsFrom(accounts []Account, model string) []string {
	var seen map[string]struct{}
	var out []string
	for i := range accounts {
		mapped, matched := accounts[i].ResolveMappedModel(model)
		mapped = strings.TrimSpace(mapped)
		if !matched || mapped == "" || mapped == model {
			continue
		}
		if seen == nil {
			seen = map[string]struct{}{}
		}
		if _, dup := seen[mapped]; dup {
			continue
		}
		seen[mapped] = struct{}{}
		out = append(out, mapped)
	}
	return out
}

var inflightUnpricedLastLog atomic.Int64

func logInflightUnpriced(model string, groupID *int64) {
	now := time.Now().UnixNano()
	last := inflightUnpricedLastLog.Load()
	if now-last < int64(inflightUnpricedLogInterval) || !inflightUnpricedLastLog.CompareAndSwap(last, now) {
		return
	}
	var gid int64
	if groupID != nil {
		gid = *groupID
	}
	logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation cannot price model=%q group=%d; request admitted without reservation (fail-open, throttled log)", model, gid)
}

// inflightBillingModelCandidates 与计费路径一致地挑选计费模型：
// 返回 primary（计费侧首选的计费模型）与 fallbacks（计费侧 billableModelWithFallback
// 在首选模型查无价时回退到的实际转发模型：渠道映射模型 → 账号级映射模型）。
//   - channel_mapped（默认）→ 映射后模型（同时估算请求模型，取较高者）；
//   - requested → 请求模型；
//   - upstream / response_model 在准入时未知 → 取请求模型与映射模型两者较高估算。
func inflightBillingModelCandidates(ctx context.Context, deps inflightEstimateDeps, apiKey *APIKey, model string) (primary, fallbacks []string, upstreamInput string) {
	upstreamInput = model
	primary = []string{model}
	if apiKey == nil || apiKey.GroupID == nil {
		return primary, nil, upstreamInput
	}
	if deps.resolveMapping != nil {
		m := deps.resolveMapping(ctx, *apiKey.GroupID, model)
		if mapped := m.MappedModel; mapped != "" && mapped != model {
			upstreamInput = mapped
			if m.BillingModelSource == BillingModelSourceRequested {
				fallbacks = append(fallbacks, mapped)
			} else {
				primary = []string{mapped, model}
			}
		}
	}
	return primary, fallbacks, upstreamInput
}

func inflightPricingAt(ctx context.Context) time.Time {
	if ts := RequestPricingAtFromContext(ctx); !ts.IsZero() {
		return ts
	}
	return timezone.Now()
}

func (d inflightEstimateDeps) baseRate(ctx context.Context, apiKey *APIKey) float64 {
	rate := 1.0
	if d.cfg != nil && d.cfg.Default.RateMultiplier > 0 {
		rate = d.cfg.Default.RateMultiplier
	}
	if apiKey != nil && apiKey.GroupID != nil && apiKey.Group != nil {
		rate = apiKey.Group.RateMultiplier
		if d.userGroupRate != nil && apiKey.User != nil {
			rate = d.userGroupRate(ctx, apiKey.User.ID, *apiKey.GroupID, rate)
		}
	}
	return rate
}

func (d inflightEstimateDeps) rates(ctx context.Context, apiKey *APIKey, pricingAt time.Time) (text, image float64) {
	return computePeakAwareMultipliers(apiKey, d.baseRate(ctx, apiKey), pricingAt)
}

func tokenCounts(cfg config.InflightReservationConfig, bodyBytes, maxTokens int) (int, int) {
	inputTokens := 0
	if bodyBytes > 0 {
		inputTokens = bodyBytes / inflightInputBytesPerTokenEstimate
	}
	if cfg.MaxInputTokens > 0 && inputTokens > cfg.MaxInputTokens {
		inputTokens = cfg.MaxInputTokens
	}
	outputTokens := maxTokens
	if outputTokens <= 0 {
		outputTokens = cfg.DefaultMaxTokens
		if outputTokens <= 0 {
			outputTokens = defaultInflightDefaultMaxTokens
		}
	}
	if cfg.MaxOutputTokens > 0 && outputTokens > cfg.MaxOutputTokens {
		outputTokens = cfg.MaxOutputTokens
	}
	return inputTokens, outputTokens
}

func maxPerRequestPrice(resolved *ResolvedPricing) float64 {
	if resolved == nil {
		return 0
	}
	p := resolved.DefaultPerRequestPrice
	for _, tier := range resolved.RequestTiers {
		if tier.PerRequestPrice != nil && *tier.PerRequestPrice > p {
			p = *tier.PerRequestPrice
		}
	}
	return p
}

func satAddInt(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 {
		return a
	}
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

func satMulInt(a, b int) int {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt/b {
		return math.MaxInt
	}
	return a * b
}

func validCost(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }

func (d inflightEstimateDeps) inflightTokenPricing(resolved *ResolvedPricing, model string, input int) *ModelPricing {
	if resolved != nil && (resolved.Mode == BillingModeToken || resolved.Mode == "") && d.resolver != nil {
		if p := d.resolver.GetIntervalPricing(resolved, input); p != nil {
			return p
		}
	}
	if d.billing == nil {
		return nil
	}
	p, _ := d.billing.GetModelPricing(model)
	return p
}

// estimateOne 估算单个候选计费模型（未乘倍率的 token 部分与按次部分分开返回，便于套用不同倍率）。
func (d inflightEstimateDeps) estimateOne(ctx context.Context, apiKey *APIKey, model string, req InflightEstimateRequest, textRate, imageRate float64) float64 {
	cfg := inflightReservationCfg(d.cfg)
	units := req.Units
	if units <= 0 {
		units = 1
	}
	var resolved *ResolvedPricing
	if d.resolver != nil {
		in := PricingInput{Model: model}
		if apiKey != nil {
			in.GroupID = apiKey.GroupID
			in.Group = apiKey.Group
		}
		resolved = d.resolver.Resolve(ctx, in)
	}

	perRequestMode := resolved != nil && (resolved.Mode == BillingModePerRequest || resolved.Mode == BillingModeImage || resolved.Mode == BillingModeVideo)
	if req.FixedOnly && !perRequestMode {
		if req.tokenPriced != nil && resolved != nil && resolved.Mode == BillingModeToken && resolved.BasePricing != nil {
			*req.tokenPriced = true
		}
		if req.TokenHold == nil || textRate <= 0 {
			return 0
		}
		// 只按长度和输出上限粗估，不分词、不解析正文、不查历史缓存。
		in, out := tokenCounts(cfg, req.BodyBytes, req.MaxTokens)
		pricing := d.inflightTokenPricing(resolved, model, in)
		if pricing == nil {
			req.TokenHold.Metered = true
			return 0
		}
		cost := (float64(in)*pricing.InputPricePerToken + float64(out)*pricing.OutputPricePerToken) * textRate * resolvedChannelTimeMultiplier(resolved, inflightPricingAt(ctx))
		if validCost(cost) {
			req.TokenHold.Metered = true
			req.TokenHold.Amount = math.Max(req.TokenHold.Amount, cost)
			if req.tokenPriced != nil {
				*req.tokenPriced = true
			}
		}
		return 0
	}
	inputTokens, outputTokens := costGuardTokenCounts(d.billing, cfg, model, req.BodyBytes, req.MaxTokens)
	if costGuardAvailable() && req.inputTokens != nil {
		inputTokens = *req.inputTokens
	}
	effectiveTier := ""
	switch normalizeBillingServiceTier(req.ServiceTier) {
	case "ultrafast":
		effectiveTier = "ultrafast"
	case "priority", "fast":
		if apiKey == nil || apiKey.Group == nil || !apiKey.Group.FreeOpenAIFast {
			effectiveTier = "priority"
		}
	}
	if (req.Turns > 1 || req.ExtraTurnBodyBytes > 0) && apiKey != nil && apiKey.Group != nil {
		if apiKey.Group.ForceOpenAIUltrafast && openAIModelSupportsUltrafast(model) {
			effectiveTier = "ultrafast"
		} else if effectiveTier == "" && apiKey.Group.ForceOpenAIFast && !apiKey.Group.FreeOpenAIFast {
			effectiveTier = "priority"
		}
	}
	useUnifiedTurnPricing := req.Turns > 1 || req.ExtraTurnBodyBytes > 0 || effectiveTier != "" || req.ReasoningEffort != ""
	pricingAt := inflightPricingAt(ctx)
	tokenCostForTurn := func(inTok, outTok int) float64 {
		var baseCost float64
		pricingContext := inTok
		if resolved != nil && costGuardAvailable() && !resolved.longContextPricingEnabled {
			pricingContext = 1
		}
		pricing := d.inflightTokenPricing(resolved, model, pricingContext)
		if pricing != nil {
			// fork(cost-guard): only reuse this API key/model's previous cache usage.
			cache := costguard.InputEstimate{Price: pricing.InputPricePerToken}
			if costGuardAvailable() {
				pricing = costGuardLongContextPricing(d.billing, resolved, pricing, apiKey, inTok)
				cache = costGuardInputEstimate(pricing, apiKey, req.Model)
			}
			baseCost = (float64(inTok)*cache.Price + float64(outTok)*pricing.OutputPricePerToken) * textRate * resolvedChannelTimeMultiplier(resolved, pricingAt)
		}
		if useUnifiedTurnPricing && d.billing != nil {
			best := baseCost
			evalEffort := func(effort string) {
				costInput := CostInput{
					Ctx:             ctx,
					Model:           model,
					Tokens:          UsageTokens{InputTokens: inTok, OutputTokens: outTok},
					RequestCount:    1,
					RateMultiplier:  textRate,
					PricingAt:       pricingAt,
					ServiceTier:     effectiveTier,
					ReasoningEffort: effort,
					Resolver:        d.resolver,
					Resolved:        resolved,
				}
				if apiKey != nil && apiKey.Group != nil {
					costInput.GroupID = &apiKey.Group.ID
					costInput.Group = apiKey.Group
				}
				if b, err := d.billing.CalculateCostUnified(costInput); err == nil && b != nil && validCost(b.ActualCost) && b.ActualCost > best {
					best = b.ActualCost
				}
			}
			evalEffort(req.ReasoningEffort)
			if strings.EqualFold(req.ReasoningEffort, "max") {
				evalEffort("xhigh")
			}
			return best
		}
		return baseCost
	}
	tokenCost := func() float64 {
		if req.Turns <= 1 && req.ExtraTurnBodyBytes <= 0 {
			return tokenCostForTurn(inputTokens, outputTokens)
		}
		turns := req.Turns
		if turns <= 1 {
			turns = 1
		}
		extra := req.ExtraTurnBodyBytes
		if extra < 0 {
			extra = 0
		}
		extraTokens := min(extra/inflightInputBytesPerTokenEstimate, defaultInflightMultiTurnMaxInputTokens)
		var sum float64
		for turn := 0; turn < turns; turn++ {
			if turn > 0 {
				replayTokens := satMulInt(turn, outputTokens)
				tIn := satAddInt(inputTokens, satAddInt(extraTokens, replayTokens))
				sum += tokenCostForTurn(tIn, outputTokens)
				continue
			}
			sum += tokenCostForTurn(inputTokens, outputTokens)
		}
		return sum
	}

	var cost float64
	// Reuse settlement's media pricing order instead of comparing channel prices to catalog prices.
	media := &OpenAIGatewayService{billingService: d.billing, resolver: d.resolver}
	switch req.Kind {
	case InflightEstimateImage:
		if resolved != nil && resolved.Mode == BillingModeToken &&
			(resolved.Source == PricingSourceChannel || resolved.Source == PricingSourceGroup) &&
			!imageCountBillingApplies(apiKey, true) {
			// These images are settled by actual tokens, not by a fixed fee.
			if req.tokenPriced != nil {
				*req.tokenPriced = true
			}
			return 0
		}
		if d.billing != nil {
			tiers := []string{ImageBillingSize1K, ImageBillingSize2K, ImageBillingSize4K, ImageBillingSize8K}
			if tier, ok := ClassifyImageBillingTier(req.ImageSize); ok {
				tiers = []string{tier}
			}
			for _, tier := range tiers {
				if b := media.calculateOpenAIImageCost(ctx, model, apiKey, &OpenAIForwardResult{ImageCount: units, ImageSize: tier}, imageRate); b != nil && b.ActualCost > cost {
					cost = b.ActualCost
				}
			}
		}
	case InflightEstimateVideo:
		if d.billing != nil {
			videoRate := resolveVideoRateMultiplier(apiKey, d.baseRate(ctx, apiKey))
			resolutions := []string{VideoBillingResolution480P, VideoBillingResolution720P, VideoBillingResolution1080P, VideoBillingResolution8K}
			if resolution, ok := LookupVideoBillingResolution(req.VideoResolution); ok {
				resolutions = []string{resolution}
			}
			for _, resolution := range resolutions {
				result := &OpenAIForwardResult{VideoCount: units, VideoResolution: resolution, VideoDurationSeconds: req.VideoDurationSeconds}
				if b := media.calculateOpenAIVideoCost(ctx, model, apiKey, result, videoRate); b != nil && b.ActualCost > cost {
					cost = b.ActualCost
				}
			}
		}
	case InflightEstimateAudio:
		if perRequestMode && resolved.Mode == BillingModePerRequest {
			u := req.AudioUnits
			if u <= 0 {
				u = 1
			}
			cost = maxPerRequestPrice(resolved) * u * textRate
		}
		if d.billing != nil && req.AudioUnits > 0 {
			if b := d.billing.CalculateAudioCost(req.AudioMode, req.AudioUnits, groupAudioPriceConfigFromAPIKey(apiKey), textRate); b != nil && b.ActualCost > cost {
				cost = b.ActualCost
			}
		}
	default:
		if perRequestMode {
			rate := textRate
			if resolved.Mode == BillingModeImage {
				rate = imageRate
			}
			cost = maxPerRequestPrice(resolved) * float64(units) * rate
		} else if req.Kind != InflightEstimatePerRequest {
			cost = tokenCost()
		}
	}
	if req.SearchCalls > 0 {
		if d.billing != nil {
			if b := d.billing.CalculateSearchCost(req.SearchCalls, groupSearchPricePer1kFromAPIKey(apiKey), textRate); b != nil && b.ActualCost > 0 {
				cost += b.ActualCost
			}
		}
	}
	if !validCost(cost) {
		return 0
	}
	return cost
}

// estimate 返回保守的单请求费用（USD，已乘倍率）；无法定价返回 (0,false)。
func (d inflightEstimateDeps) estimate(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest) (float64, bool) {
	if apiKey == nil || apiKey.User == nil {
		return 0, false
	}
	if req.Model == "" || (req.Kind == InflightEstimateAudio && req.AudioUnits <= 0) {
		// 非计量请求（媒体状态查询、custom-voices 等）：无需预留，也不算「无法定价」。
		return 0, true
	}
	pricingAt := inflightPricingAt(ctx)
	textRate, imageRate := d.rates(ctx, apiKey, pricingAt)
	if textRate <= 0 && imageRate <= 0 && resolveVideoRateMultiplier(apiKey, d.baseRate(ctx, apiKey)) <= 0 {
		// 免费分组：不计费，也无需预留。
		return 0, true
	}
	if !req.FixedOnly && costGuardAvailable() && req.Kind == InflightEstimateToken && req.Body != nil {
		input, err := estimateCostGuardInputTokens(req.Model, req.Body)
		if err != nil {
			// An unknown input shape is not evidence of insufficient balance.
			return 0, true
		}
		req.inputTokens = &input
	}
	composite := apiKey.Group != nil && apiKey.Group.Platform == PlatformComposite
	if composite {
		if _, resolved := ResolvedTargetPlatformFromContext(ctx); !resolved {
			if candidates := CompositeCandidatePlatformsFromContext(ctx); len(candidates) > 0 {
				best := 0.0
				priced := false
				for _, candPlatform := range candidates {
					if compositePoolPlatformDenied(ctx, candPlatform) {
						continue
					}
					candCtx := WithResolvedTargetPlatform(ctx, candPlatform)
					if c, known := d.estimateForContext(candCtx, apiKey, req, textRate, imageRate, true); known {
						priced = true
						if c > best {
							best = c
						}
					}
				}
				if !priced {
					logInflightUnpriced(req.Model, apiKey.GroupID)
					return 0, false
				}
				return best, true
			}
		}
	}
	best, priced := d.estimateForContext(ctx, apiKey, req, textRate, imageRate, composite)
	if !priced {
		logInflightUnpriced(req.Model, apiKey.GroupID)
		return 0, false
	}
	return best, true
}

func (d inflightEstimateDeps) estimateForContext(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest, textRate, imageRate float64, composite bool) (float64, bool) {
	primary, fallbacks, upstreamInput := inflightBillingModelCandidates(ctx, d, apiKey, req.Model)
	tokenPriced := false
	req.tokenPriced = &tokenPriced
	bestOf := func(models []string) float64 {
		best := 0.0
		for _, m := range models {
			if c := d.estimateOne(ctx, apiKey, m, req, textRate, imageRate); c > best {
				best = c
			}
		}
		return best
	}
	best := bestOf(primary)
	// composite 分组：计费侧除非别名有显式渠道价，否则按实际转发的具体模型计费；
	// 别名本身可能命中家族模糊价（低估），因此与候选具体模型一起取最高。
	if best <= 0 && tokenPriced && !composite {
		return 0, true
	}
	if best <= 0 || composite {
		// 与 billableModelWithFallback 同口径：首选模型无价时回退到实际转发模型。
		if c := bestOf(fallbacks); c > best {
			best = c
		}
		// 账号级映射候选（读调度器快照）仅在仍无法定价或 composite 时才查，已定价模型不触发。
		if (best <= 0 || composite) && d.accountMappedModels != nil {
			if c := bestOf(d.accountMappedModels(ctx, apiKey, upstreamInput)); c > best {
				best = c
			}
		}
	}
	if best <= 0 {
		if req.FixedOnly {
			// No fixed price on this text interface: keep billing actual token usage.
			return 0, true
		}
		logInflightUnpriced(req.Model, apiKey.GroupID)
		return 0, false
	}
	return best, true
}

// EstimateInflightReservationCost 仅用基础定价的简化估算（保留给无 resolver 的调用方/测试）。
//
//	input_tokens  = min(bodyBytes / 4, max_input_tokens)
//	output_tokens = min(max_tokens 或 default_max_tokens, max_output_tokens)
//	cost = (input_tokens × 输入单价 + output_tokens × 输出单价) × rateMultiplier
//
// 无法取得定价时返回 (0, false)，调用方应 fail-open。
func EstimateInflightReservationCost(billing *BillingService, cfg config.InflightReservationConfig, model string, bodyBytes, maxTokens int, rateMultiplier float64) (float64, bool) {
	if billing == nil || model == "" || rateMultiplier <= 0 {
		return 0, false
	}
	pricing, err := billing.GetModelPricing(model)
	if err != nil || pricing == nil {
		return 0, false
	}
	inputTokens, outputTokens := tokenCounts(cfg, bodyBytes, maxTokens)
	cost := (float64(inputTokens)*pricing.InputPricePerToken + float64(outputTokens)*pricing.OutputPricePerToken) * rateMultiplier
	if !validCost(cost) {
		return 0, false
	}
	return cost, true
}

func inflightReservationCfg(cfg *config.Config) config.InflightReservationConfig {
	if cfg == nil {
		return config.InflightReservationConfig{}
	}
	return cfg.Billing.InflightReservation
}

func (s *GatewayService) inflightEstimateDeps() inflightEstimateDeps {
	d := inflightEstimateDeps{cfg: s.cfg, billing: s.billingService, resolver: s.resolver}
	if s.channelService != nil {
		d.resolveMapping = s.channelService.ResolveChannelMapping
	}
	d.userGroupRate = s.getUserGroupRateMultiplier
	if s.schedulerSnapshot != nil {
		snap := s.schedulerSnapshot
		d.accountMappedModels = inflightAccountMappedModelsFromSnapshot(
			func(ctx context.Context, groupID *int64, platform string, forced bool) ([]Account, error) {
				if GenericCompositePoolActive(ctx) {
					return s.listSchedulableAccountsForCompositePool(ctx, groupID, CompositeCandidatePlatformsFromContext(ctx))
				}
				if len(CompositeCandidatePlatformsFromContext(ctx)) > 0 {
					forced = true
				}
				accounts, _, err := snap.ListSchedulableAccounts(ctx, groupID, platform, forced)
				return accounts, err
			},
			func(ctx context.Context, apiKey *APIKey, model string) (context.Context, string, bool, bool) {
				resolvedCtx, platform, forced, err := s.resolvePlatform(ctx, apiKey.GroupID, apiKey.Group, model)
				return resolvedCtx, platform, forced, err == nil
			},
		)
	}
	return d
}

// EstimateInflightReservation 与计费路径同口径（计费模型 / ModelPricingResolver / 倍率）估算在途预留金额。
// 第二个返回值为 false 表示无法定价（调用方 fail-open 或按配置 fail-closed）。
func (s *GatewayService) EstimateInflightReservation(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest) (float64, bool) {
	if s == nil {
		return 0, false
	}
	return s.inflightEstimateDeps().estimate(ctx, apiKey, req)
}

func (s *OpenAIGatewayService) inflightEstimateDeps() inflightEstimateDeps {
	d := inflightEstimateDeps{cfg: s.cfg, billing: s.billingService, resolver: s.resolver}
	if s.channelService != nil {
		d.resolveMapping = s.channelService.ResolveChannelMapping
	}
	d.userGroupRate = s.ResolveUserGroupRateMultiplier
	if s.schedulerSnapshot != nil {
		snap := s.schedulerSnapshot
		d.accountMappedModels = inflightAccountMappedModelsFromSnapshot(
			func(ctx context.Context, groupID *int64, platform string, forced bool) ([]Account, error) {
				if openAICompositePoolActive(ctx) {
					return s.listSchedulableAccountsForCompositePool(ctx, groupID, CompositeCandidatePlatformsFromContext(ctx))
				}
				accounts, _, err := snap.ListSchedulableAccounts(ctx, groupID, platform, forced)
				return accounts, err
			},
			func(ctx context.Context, apiKey *APIKey, model string) (context.Context, string, bool, bool) {
				platform := PlatformOpenAI
				if apiKey.Group != nil && apiKey.Group.Platform != "" {
					if apiKey.Group.Platform == PlatformComposite {
						if resolved, ok := ResolvedTargetPlatformFromContext(ctx); ok {
							platform = resolved
						}
					} else {
						platform = apiKey.Group.Platform
					}
				}
				return ctx, NormalizeOpenAICompatiblePlatform(platform), false, true
			},
		)
	}
	return d
}

// EstimateInflightReservation 同 GatewayService.EstimateInflightReservation（OpenAI 网关倍率口径）。
func (s *OpenAIGatewayService) EstimateInflightReservation(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest) (float64, bool) {
	if s == nil {
		return 0, false
	}
	return s.inflightEstimateDeps().estimate(ctx, apiKey, req)
}
