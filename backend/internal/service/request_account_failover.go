package service

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
)

const SettingKeyAccountErrorFailoverEnabled = "account_error_failover_enabled"
const SettingKeyAccountErrorFailoverTimeoutSeconds = "account_error_failover_timeout_seconds"
const SettingKeyAccountErrorFailoverTimeoutSwitchLimit = "account_error_failover_timeout_switch_limit"
const defaultAccountFailoverTimeoutSwitchLimit = 2

func parseAccountFailoverTimeoutSwitchLimit(value string) int {
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 0 {
		return defaultAccountFailoverTimeoutSwitchLimit
	}
	return limit
}

func parseAccountFailoverTimeout(value string) int {
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 1 || seconds > 3600 {
		return 60
	}
	return seconds
}

const OpsAccountFailoverResultKey = "ops_account_failover_result"

// IsAccountErrorFailoverEnabled caches the switch per service and defaults to off.
func (s *SettingService) IsAccountErrorFailoverEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return false
	}
	s.accountErrorFailoverMu.Lock()
	defer s.accountErrorFailoverMu.Unlock()
	if time.Now().Before(s.accountErrorFailoverExpiresAt) {
		return s.accountErrorFailoverEnabled
	}
	dbCtx, cancel := context.WithTimeout(ctx, gatewayForwardingDBTimeout)
	defer cancel()
	values, err := s.settingRepo.GetMultiple(dbCtx, []string{
		SettingKeyAccountErrorFailoverEnabled, SettingKeyAccountErrorFailoverTimeoutSeconds, SettingKeyAccountErrorFailoverTimeoutSwitchLimit,
	})
	s.accountErrorFailoverEnabled = err == nil && values[SettingKeyAccountErrorFailoverEnabled] == "true"
	s.accountErrorFailoverTimeout = time.Duration(parseAccountFailoverTimeout(values[SettingKeyAccountErrorFailoverTimeoutSeconds])) * time.Second
	s.failoverTimeoutSwitchLimit = parseAccountFailoverTimeoutSwitchLimit(values[SettingKeyAccountErrorFailoverTimeoutSwitchLimit])
	ttl := gatewayForwardingCacheTTL
	if err != nil {
		ttl = gatewayForwardingErrorTTL
	}
	s.accountErrorFailoverExpiresAt = time.Now().Add(ttl)
	return s.accountErrorFailoverEnabled
}

type requestAccountFailoverKey struct{}
type requestAccountFailoverTraceKey struct{}

type RequestAccountFailoverTrace struct {
	mu                  sync.Mutex
	Actions             []string
	FailedAccountIDs    []int64
	Attempts            []AccountFailoverAttempt
	upstreams           map[int64]string
	credentials         map[int64]string
	finalAccountID      int64
	timeout             time.Duration
	timeoutSwitchLimit  int
	consecutiveTimeouts int
	pending             map[int64]<-chan struct{}
}

type AccountFailoverAttempt struct {
	AccountID   int64  `json:"account_id"`
	AccountName string `json:"account_name,omitempty"`
	StartedAt   int64  `json:"started_at_unix_ms"`
	FinishedAt  int64  `json:"finished_at_unix_ms"`
	Result      string `json:"result"`
	StatusCode  int    `json:"status_code,omitempty"`
	Message     string `json:"message,omitempty"`
}

func GetRequestAccountFailoverAttempts(ctx context.Context) []AccountFailoverAttempt {
	if ctx == nil {
		return nil
	}
	trace, _ := ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	if trace == nil {
		return nil
	}
	trace.mu.Lock()
	defer trace.mu.Unlock()
	return append([]AccountFailoverAttempt(nil), trace.Attempts...)
}

func recordAccountFailoverAttempt(ctx context.Context, c *gin.Context, attempt AccountFailoverAttempt, err error, succeeded bool, disconnected bool) {
	trace, _ := ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	if trace == nil || attempt.AccountID <= 0 {
		return
	}
	attempt.FinishedAt = time.Now().UnixMilli()
	attempt.Result = "failed"
	switch {
	case ctx.Err() != nil || disconnected:
		attempt.Result, attempt.StatusCode = "canceled", 499
	case err == nil && succeeded:
		attempt.Result, attempt.StatusCode = "success", http.StatusOK
	default:
		var failure *UpstreamFailoverError
		if errors.As(err, &failure) {
			attempt.StatusCode = failure.StatusCode
		}
	}
	if c != nil {
		if terminal, ok := GetOpsStreamError(c); ok && attempt.Result == "success" &&
			(terminal.AccountID == 0 || terminal.AccountID == attempt.AccountID) {
			attempt.Result, attempt.StatusCode = "failed", terminal.IntendedStatus
			attempt.Message = truncateString(sanitizeUpstreamErrorMessage(terminal.Message), 512)
			c.Set(OpsAccountFailoverResultKey, "failed")
		}
		if raw, ok := c.Get(OpsUpstreamErrorsKey); ok {
			if events, ok := raw.([]*OpsUpstreamErrorEvent); ok {
				for i := len(events) - 1; i >= 0; i-- {
					e := events[i]
					if e != nil && e.AccountID == attempt.AccountID && e.AtUnixMs >= attempt.StartedAt {
						attempt.AccountName = e.AccountName
						if attempt.Result == "failed" {
							attempt.StatusCode = e.UpstreamStatusCode
							attempt.Message = truncateString(sanitizeUpstreamErrorMessage(e.Message), 512)
						}
						break
					}
				}
			}
		}
	}
	trace.mu.Lock()
	trace.Attempts = append(trace.Attempts, attempt)
	trace.mu.Unlock()
}

func MarkRequestAccountFailoverAction(ctx context.Context, action string, accountID int64) {
	if !RequestAccountFailoverEnabled(ctx) {
		return
	}
	trace, _ := ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	if trace == nil {
		return
	}
	trace.mu.Lock()
	defer trace.mu.Unlock()
	trace.Actions = append(trace.Actions, action)
	if action == "switch_account" && accountID > 0 {
		for _, existing := range trace.FailedAccountIDs {
			if existing == accountID {
				return
			}
		}
		trace.FailedAccountIDs = append(trace.FailedAccountIDs, accountID)
	}
}

func GetRequestAccountFailoverTrace(ctx context.Context) (actions []string, failedAccountIDs []int64) {
	if ctx == nil {
		return nil, nil
	}
	trace, _ := ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	if trace == nil {
		return nil, nil
	}
	trace.mu.Lock()
	defer trace.mu.Unlock()
	return append([]string(nil), trace.Actions...), append([]int64(nil), trace.FailedAccountIDs...)
}

// RequestAccountFailoverEnabled keeps retries and exclusions within this request.
func RequestAccountFailoverEnabled(ctx context.Context) bool {
	return RequestAccountFailoverLimit(ctx, 0) > 0
}

func RequestAccountFailoverLimit(ctx context.Context, fallback int) int {
	if ctx != nil {
		if count, ok := ctx.Value(requestAccountFailoverKey{}).(int); ok && count > 1 {
			return count - 1
		}
	}
	return fallback
}

// Copy only the billing discriminator, without retaining request traces or bodies.
func CopyAccountFailoverBillingContext(parent, base context.Context) context.Context {
	if parent != nil {
		if count, ok := parent.Value(requestAccountFailoverKey{}).(int); ok && count > 1 {
			return context.WithValue(base, requestAccountFailoverKey{}, count)
		}
	}
	return base
}

func withRequestAccountFailoverCount(ctx context.Context, count int) context.Context {
	// Reset the decision when a request moves to a fallback group.
	ctx = context.WithValue(ctx, requestAccountFailoverKey{}, count)
	if count > 1 {
		return context.WithValue(ctx, requestAccountFailoverTraceKey{}, &RequestAccountFailoverTrace{})
	}
	return context.WithValue(ctx, requestAccountFailoverTraceKey{}, (*RequestAccountFailoverTrace)(nil))
}

func (s *GatewayService) PrepareRequestAccountFailover(ctx context.Context, groupID *int64, model, platform string) context.Context {
	if ctx.Err() != nil || !s.settingService.IsAccountErrorFailoverEnabled(ctx) {
		return withRequestAccountFailoverCount(ctx, 0)
	}
	group, resolvedGroupID, err := s.resolveGatewayGroup(ctx, groupID)
	if err != nil || group == nil || !group.AccountErrorFailoverEnabled {
		return withRequestAccountFailoverCount(ctx, 0)
	}
	groupID = resolvedGroupID
	ctx = s.withGroupContext(ctx, group)
	if group != nil {
		platform = group.Platform
	}
	forcedPlatform, forced := ctx.Value(ctxkey.ForcePlatform).(string)
	if forced && forcedPlatform != "" {
		platform = forcedPlatform
	}
	if group != nil && group.Platform == PlatformComposite && !forced {
		decision, ok, err := s.resolveCompositeRouteDecision(ctx, group, model, CompositeRouteEndpointAny)
		if err != nil || !ok {
			return withRequestAccountFailoverCount(ctx, 0)
		}
		platform, model = decision.TargetPlatform, decision.UpstreamModel
		ctx = WithCompositeRouteDecision(ctx, decision)
	}
	eligible, err := s.eligibleFailoverAccounts(ctx, groupID, platform, model, forced)
	if err != nil {
		return withRequestAccountFailoverCount(ctx, 0)
	}
	return s.settingService.withRequestAccountFailoverPolicy(withRequestAccountFailoverAccounts(ctx, eligible))
}

func (s *GatewayService) eligibleFailoverAccounts(ctx context.Context, groupID *int64, platform, model string, forced bool) ([]Account, error) {
	accounts, mixed, err := s.listSchedulableAccounts(ctx, groupID, platform, forced)
	if err != nil {
		return nil, err
	}
	eligible := make([]Account, 0, len(accounts))
	for i := range accounts {
		a := &accounts[i]
		if s.isAccountSchedulableForSelection(a) && s.isAccountAllowedForPlatform(a, platform, mixed) &&
			(model == "" || s.isModelSupportedByAccountWithContext(ctx, a, model)) &&
			s.isAccountSchedulableForModelSelection(ctx, a, model) && s.isAccountSchedulableForQuota(a) {
			eligible = append(eligible, *a)
		}
	}
	return eligible, nil
}

func (s *OpenAIGatewayService) PrepareRequestAccountFailover(ctx context.Context, groupID *int64, group *Group, model, platform string, capabilities ...OpenAIEndpointCapability) context.Context {
	if ctx.Err() != nil || !s.settingService.IsAccountErrorFailoverEnabled(ctx) ||
		groupID == nil || group == nil || group.ID != *groupID || !group.AccountErrorFailoverEnabled {
		return withRequestAccountFailoverCount(ctx, 0)
	}
	platform = NormalizeOpenAICompatiblePlatform(platform)
	capability := OpenAIEndpointCapability("")
	if len(capabilities) > 0 {
		capability = capabilities[0]
	}
	eligible, err := s.eligibleFailoverAccounts(ctx, groupID, platform, model, capability)
	if err != nil {
		return withRequestAccountFailoverCount(ctx, 0)
	}
	return s.settingService.withRequestAccountFailoverPolicy(withRequestAccountFailoverAccounts(ctx, eligible))
}

func (s *OpenAIGatewayService) eligibleFailoverAccounts(ctx context.Context, groupID *int64, platform, model string, capability OpenAIEndpointCapability) ([]Account, error) {
	accounts, err := s.listSchedulableAccounts(ctx, groupID, platform)
	if err != nil {
		return nil, err
	}
	eligible := make([]Account, 0, len(accounts))
	for i := range accounts {
		if OpenAIImagesEndpointFromContext(ctx) && !accounts[i].SupportsOpenAIImageCapability(OpenAIImagesCapabilityBasic) {
			continue
		}
		if openAICompatibleAccountEligibilityFailureReason(ctx, &accounts[i], platform, model, false, capability) == "" &&
			!s.isOpenAIAccountRequestRuntimeBlocked(&accounts[i], model) {
			eligible = append(eligible, accounts[i])
		}
	}
	return eligible, nil
}

func (s *SettingService) withRequestAccountFailoverPolicy(ctx context.Context) context.Context {
	trace, _ := ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	if trace != nil {
		s.accountErrorFailoverMu.Lock()
		trace.timeout = s.accountErrorFailoverTimeout
		trace.timeoutSwitchLimit = s.failoverTimeoutSwitchLimit
		s.accountErrorFailoverMu.Unlock()
	}
	return ctx
}

// ForwardWithAccountRetries leaves retries to the handler's account-selection
// loop so an enabled failover request advances to the next account immediately.
func ForwardWithAccountRetries[T any](ctx context.Context, c *gin.Context, forward func() (*T, error)) (out *T, forwardErr error) {
	if !RequestAccountFailoverEnabled(ctx) {
		return forward()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	accountID, _ := ctx.Value(ctxkey.AccountID).(int64)
	if c != nil && c.Request != nil {
		accountID, _ = c.Request.Context().Value(ctxkey.AccountID).(int64)
	}
	attempt := AccountFailoverAttempt{AccountID: accountID, StartedAt: time.Now().UnixMilli()}
	disconnected := false
	defer func() {
		recordAccountFailoverAttempt(ctx, c, attempt, forwardErr, out != nil, disconnected)
	}()
	if c != nil {
		c.Set(ResponseCommittedKey, false)
		c.Set(OpsAccountFailoverResultKey, "failed")
	}
	result, err := forward()
	if ctx.Err() != nil {
		if errors.Is(err, pkghttputil.ErrUpstreamDrainTimeout) {
			return result, err
		}
		return result, ctx.Err()
	}
	switch partial := any(result).(type) {
	case *ForwardResult:
		if partial != nil && partial.ClientDisconnect {
			disconnected = true
			if c != nil {
				c.Set(OpsAccountFailoverResultKey, "canceled")
			}
			return result, err
		}
	case *OpenAIForwardResult:
		if partial != nil && partial.ClientDisconnect {
			disconnected = true
			if c != nil {
				c.Set(OpsAccountFailoverResultKey, "canceled")
			}
			return result, err
		}
	}
	err = requestAccountFailoverError(ctx, err)
	if c != nil && err == nil && result != nil {
		c.Set(OpsAccountFailoverResultKey, "success")
	}
	var failure *UpstreamFailoverError
	if c != nil && c.GetBool(conversationOutputStartedKey) && errors.As(err, &failure) {
		copy := *failure
		copy.NextAccountAction = NextAccountStop
		copy.SafeToFailoverAfterWrite = false
		err = &copy
	}
	if RequestAccountFailoverEnabled(ctx) && errors.As(err, &failure) && failure.ShouldRetryNextAccount() {
		copy := *failure
		copy.RetryableOnSameAccount = false
		copy.SameAccountRetryDeadline = time.Time{}
		copy.SkipAccountCooldown = true
		if requestAccountFailoverFinalAttempt(ctx, accountID) {
			copy.PoolExhausted = true
			copy.NextAccountAction = NextAccountStop
		}
		err = &copy
	}
	return result, err
}

// An HTTP 200 or partial usage from an earlier account is not proof of success.
func RequestAccountFailoverResult(c *gin.Context) string {
	if c == nil || c.Request == nil || !RequestAccountFailoverEnabled(c.Request.Context()) {
		return ""
	}
	if c.Request.Context().Err() != nil {
		return "canceled"
	}
	return c.GetString(OpsAccountFailoverResultKey)
}

// Credential errors remain local to the request; never expose token-provider details.
func requestAccountCredentialError(ctx context.Context, err error) error {
	if err == nil || !RequestAccountFailoverEnabled(ctx) {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var failure *UpstreamFailoverError
	if errors.As(err, &failure) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return &UpstreamFailoverError{
		StatusCode:        http.StatusServiceUnavailable,
		Stage:             GatewayFailureStageAccountAuth,
		Scope:             GatewayFailureScopeAccount,
		Reason:            "account_credential_unavailable",
		NextAccountAction: NextAccountRetry,
		ClientStatusCode:  http.StatusServiceUnavailable,
		ClientMessage:     "No healthy account credentials are currently available",
	}
}

func requestAccountFailoverEnabled(c *gin.Context) bool {
	return c != nil && c.Request != nil && RequestAccountFailoverEnabled(c.Request.Context())
}

func accountFailoverContext(c *gin.Context) context.Context {
	if c == nil || c.Request == nil {
		return nil
	}
	return c.Request.Context()
}
