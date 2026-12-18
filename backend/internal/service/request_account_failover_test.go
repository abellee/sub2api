package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestForwardWithAccountRetries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name      string
		accounts  int
		succeedAt int
		partial   bool
		write     bool
		stop      bool
		wantCalls int
	}{
		{name: "single account", accounts: 1, wantCalls: 1},
		{name: "failure advances in handler", accounts: 2, wantCalls: 1},
		{name: "success returns", accounts: 2, succeedAt: 1, wantCalls: 1},
		{name: "partial result returns", accounts: 2, partial: true, wantCalls: 1},
		{name: "written response returns", accounts: 2, write: true, wantCalls: 1},
		{name: "stop preserved", accounts: 2, stop: true, wantCalls: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := withRequestAccountFailoverCount(context.Background(), tt.accounts)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
			calls := 0
			original := &UpstreamFailoverError{StatusCode: 502, RetryableOnSameAccount: true}
			if tt.stop {
				original.NextAccountAction = NextAccountStop
			}
			result, err := ForwardWithAccountRetries(ctx, c, func() (*OpenAIForwardResult, error) {
				calls++
				if calls == tt.succeedAt {
					return &OpenAIForwardResult{}, nil
				}
				if tt.write {
					_, _ = c.Writer.WriteString("data: partial output\n\n")
				}
				if tt.partial {
					return &OpenAIForwardResult{ImageCount: 1}, original
				}
				return nil, original
			})
			require.Equal(t, tt.wantCalls, calls)
			if tt.succeedAt > 0 {
				require.NoError(t, err)
				require.NotNil(t, result)
			} else {
				var failure *UpstreamFailoverError
				require.ErrorAs(t, err, &failure)
			}
			require.True(t, original.RetryableOnSameAccount, "shared errors must not be mutated")
		})
	}
}

func TestForwardWithAccountRetriesDrainTimeoutKeepsUsageAndCause(t *testing.T) {
	ctx, cancel := context.WithCancel(withRequestAccountFailoverCount(t.Context(), 2))
	defer cancel()
	partial := &ForwardResult{Usage: ClaudeUsage{InputTokens: 15}, ClientDisconnect: true}
	calls := 0
	result, err := ForwardWithAccountRetries(ctx, nil, func() (*ForwardResult, error) {
		calls++
		cancel()
		return partial, errors.Join(pkghttputil.ErrUpstreamDrainTimeout, context.Canceled)
	})
	require.Same(t, partial, result)
	require.ErrorIs(t, err, pkghttputil.ErrUpstreamDrainTimeout)
	require.Equal(t, 1, calls)
}

func TestForwardWithAccountRetriesCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(withRequestAccountFailoverCount(context.Background(), 2))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
	calls := 0
	_, err := ForwardWithAccountRetries(ctx, c, func() (*OpenAIForwardResult, error) {
		calls++
		cancel()
		return nil, &UpstreamFailoverError{StatusCode: 502}
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, calls)
}

func TestRequestAccountFailoverPreservesAccountState(t *testing.T) {
	ctx := withRequestAccountFailoverCount(context.Background(), 2)
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	limiter := &RateLimitService{}
	for _, status := range []int{401, 403, 429, 502, 503} {
		require.False(t, limiter.HandleUpstreamError(ctx, account, status, nil, []byte(`{"error":{"message":"unavailable"}}`)))
		require.False(t, limiter.HandleTempUnschedulable(ctx, account, status, nil))
		require.Equal(t, ErrorPolicyNone, limiter.CheckErrorPolicy(ctx, account, status, nil))
	}
	require.True(t, account.IsSchedulable())
	require.False(t, limiter.HandleStreamTimeout(ctx, account, "test-model"))
	require.False(t, limiter.ObserveOpenAIAPIKeyHealthFailure(ctx, account, errors.New("upstream unavailable")))
	require.Equal(t, 11, RequestAccountFailoverLimit(withRequestAccountFailoverCount(ctx, 12), 1))
	single := withRequestAccountFailoverCount(ctx, 1)
	require.False(t, RequestAccountFailoverEnabled(single))
	require.Equal(t, 10, RequestAccountFailoverLimit(single, 10))
}

func TestRequestAccountFailoverTraceRecordsEnabledActions(t *testing.T) {
	enabled := withRequestAccountFailoverCount(context.Background(), 3)
	MarkRequestAccountFailoverAction(enabled, "retry_same_account", 12)
	MarkRequestAccountFailoverAction(enabled, "switch_account", 12)
	MarkRequestAccountFailoverAction(enabled, "switch_account", 12)

	actions, accounts := GetRequestAccountFailoverTrace(enabled)
	require.Equal(t, []string{"retry_same_account", "switch_account", "switch_account"}, actions)
	require.Equal(t, []int64{12}, accounts)

	disabled := withRequestAccountFailoverCount(context.Background(), 1)
	MarkRequestAccountFailoverAction(disabled, "switch_account", 99)
	actions, accounts = GetRequestAccountFailoverTrace(disabled)
	require.Empty(t, actions)
	require.Empty(t, accounts)
}

func TestAccountCredentialFailoverPreservesSingleAccount(t *testing.T) {
	account := &Account{Type: AccountTypeAPIKey, Platform: PlatformOpenAI}
	for _, getToken := range []func(context.Context, *Account) (string, string, error){
		(&GatewayService{}).GetAccessToken,
		(&OpenAIGatewayService{}).GetAccessToken,
	} {
		_, _, singleErr := getToken(context.Background(), account)
		require.EqualError(t, singleErr, "api_key not found in credentials")
		_, _, multiErr := getToken(withRequestAccountFailoverCount(context.Background(), 2), account)
		var failure *UpstreamFailoverError
		require.ErrorAs(t, multiErr, &failure)
		require.True(t, failure.IsCredentialFailure())
		require.True(t, failure.ShouldRetryNextAccount())
		require.NotContains(t, failure.ClientMessage, "api_key")
	}
}

func TestPrepareRequestAccountFailoverCanceledSkipsRepository(t *testing.T) {
	ctx, cancel := context.WithCancel(withRequestAccountFailoverCount(context.Background(), 2))
	cancel()
	require.False(t, RequestAccountFailoverEnabled((&GatewayService{}).PrepareRequestAccountFailover(ctx, nil, "model", PlatformAnthropic)))
	require.False(t, RequestAccountFailoverEnabled((&OpenAIGatewayService{}).PrepareRequestAccountFailover(ctx, nil, nil, "model", PlatformOpenAI)))
}

func TestRequestAccountFailoverSwitchDisabledSkipsRepository(t *testing.T) {
	for _, settings := range []*SettingService{nil, NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{}}, nil)} {
		ctx := withRequestAccountFailoverCount(context.Background(), 2)
		gateway := &GatewayService{settingService: settings}
		openai := &OpenAIGatewayService{settingService: settings}
		require.False(t, RequestAccountFailoverEnabled(gateway.PrepareRequestAccountFailover(ctx, nil, "model", PlatformAnthropic)))
		require.False(t, RequestAccountFailoverEnabled(openai.PrepareRequestAccountFailover(ctx, nil, nil, "model", PlatformOpenAI)))
	}
}

func TestRequestAccountFailoverSwitchSavedAndRefreshed(t *testing.T) {
	settings := NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{SettingKeyAccountErrorFailoverEnabled: "true"}}, nil)
	require.True(t, settings.IsAccountErrorFailoverEnabled(context.Background()), "load persisted switch on startup")
	settings.refreshCachedSettings(&SystemSettings{AccountErrorFailoverEnabled: false})
	require.False(t, settings.IsAccountErrorFailoverEnabled(context.Background()))
	settings.refreshCachedSettings(&SystemSettings{AccountErrorFailoverEnabled: true})
	require.True(t, settings.IsAccountErrorFailoverEnabled(context.Background()))
}

func TestRequestAccountFailoverPolicyLoadedAndRefreshed(t *testing.T) {
	settings := NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{
		SettingKeyAccountErrorFailoverEnabled:            "true",
		SettingKeyAccountErrorFailoverTimeoutSeconds:     "5",
		SettingKeyAccountErrorFailoverTimeoutSwitchLimit: "3",
	}}, &config.Config{})
	require.True(t, settings.IsAccountErrorFailoverEnabled(t.Context()))
	ctx := settings.withRequestAccountFailoverPolicy(withRequestAccountFailoverCount(t.Context(), 2))
	trace, ok := ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	require.True(t, ok)
	require.Equal(t, 5*time.Second, trace.timeout)
	require.Equal(t, 3, trace.timeoutSwitchLimit)
	settings.refreshCachedSettings(&SystemSettings{AccountErrorFailoverEnabled: true, AccountErrorFailoverTimeoutSeconds: 8})
	ctx = settings.withRequestAccountFailoverPolicy(withRequestAccountFailoverCount(t.Context(), 2))
	trace, ok = ctx.Value(requestAccountFailoverTraceKey{}).(*RequestAccountFailoverTrace)
	require.True(t, ok)
	require.Equal(t, 8*time.Second, trace.timeout)
	require.Zero(t, trace.timeoutSwitchLimit)
	defaults := settings.parseSettings(map[string]string{})
	require.Equal(t, 60, defaults.AccountErrorFailoverTimeoutSeconds)
	require.Equal(t, 2, defaults.AccountFailoverTimeoutSwitchLimit)
	require.Zero(t, parseAccountFailoverTimeoutSwitchLimit("0"))
	require.Equal(t, 2, parseAccountFailoverTimeoutSwitchLimit("-1"))
}

type requestAccountFailoverAccountRepo struct {
	AccountRepository
	accounts []Account
}

func (r requestAccountFailoverAccountRepo) ListSchedulableUngroupedByPlatform(context.Context, string) ([]Account, error) {
	return r.accounts, nil
}

func (r requestAccountFailoverAccountRepo) ListSchedulableByGroupIDAndPlatform(context.Context, int64, string) ([]Account, error) {
	return r.accounts, nil
}

type requestAccountFailoverGroupRepo struct {
	GroupRepository
	groups map[int64]*Group
}

func (r requestAccountFailoverGroupRepo) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if group := r.groups[id]; group != nil {
		return group, nil
	}
	return nil, ErrGroupNotFound
}

func TestRequestAccountFailoverRequiresBothSwitches(t *testing.T) {
	for _, systemEnabled := range []bool{false, true} {
		for _, groupEnabled := range []bool{false, true} {
			value := "false"
			if systemEnabled {
				value = "true"
			}
			settings := NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{SettingKeyAccountErrorFailoverEnabled: value}}, nil)
			group := &Group{ID: 1, Platform: PlatformOpenAI, AccountErrorFailoverEnabled: groupEnabled}
			groups := requestAccountFailoverGroupRepo{groups: map[int64]*Group{1: group}}
			want := systemEnabled && groupEnabled
			var accounts AccountRepository
			if want {
				accounts = requestAccountFailoverAccountRepo{accounts: []Account{
					{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true},
					{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true},
				}}
			}
			gateway := &GatewayService{accountRepo: accounts, groupRepo: groups, settingService: settings}
			openai := &OpenAIGatewayService{accountRepo: accounts, settingService: settings}
			ctx := withRequestAccountFailoverCount(context.Background(), 2)
			require.Equal(t, want, RequestAccountFailoverEnabled(gateway.PrepareRequestAccountFailover(ctx, &group.ID, "", PlatformOpenAI)))
			require.Equal(t, want, RequestAccountFailoverEnabled(openai.PrepareRequestAccountFailover(ctx, &group.ID, group, "", PlatformOpenAI)))
		}
	}
}

func TestRequestAccountFailoverResetsForMissingOrFallbackGroup(t *testing.T) {
	settings := NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{SettingKeyAccountErrorFailoverEnabled: "true"}}, nil)
	fallbackID := int64(2)
	group := &Group{ID: 1, Platform: PlatformAnthropic, AccountErrorFailoverEnabled: true, ClaudeCodeOnly: true, FallbackGroupID: &fallbackID}
	groups := requestAccountFailoverGroupRepo{groups: map[int64]*Group{
		1: group,
		2: {ID: 2, Platform: PlatformAnthropic, AccountErrorFailoverEnabled: false},
	}}
	gateway := &GatewayService{groupRepo: groups, settingService: settings}
	openai := &OpenAIGatewayService{settingService: settings}
	ctx := withRequestAccountFailoverCount(context.Background(), 2)
	require.False(t, RequestAccountFailoverEnabled(gateway.PrepareRequestAccountFailover(ctx, &group.ID, "", PlatformAnthropic)))
	require.False(t, RequestAccountFailoverEnabled(gateway.PrepareRequestAccountFailover(ctx, nil, "", PlatformOpenAI)))
	require.False(t, RequestAccountFailoverEnabled(openai.PrepareRequestAccountFailover(ctx, nil, nil, "", PlatformOpenAI)))
	require.False(t, RequestAccountFailoverEnabled(openai.PrepareRequestAccountFailover(ctx, &fallbackID, group, "", PlatformOpenAI)))
}

func TestPrepareRequestAccountFailoverCountsOnlyEnabledAccounts(t *testing.T) {
	for _, activeCount := range []int{1, 2} {
		settings := NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{SettingKeyAccountErrorFailoverEnabled: "true"}}, nil)
		accounts := []Account{
			{ID: 90, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusDisabled, Schedulable: true},
			{ID: 91, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: false},
		}
		for id := 1; id <= activeCount; id++ {
			accounts = append(accounts, Account{ID: int64(id), Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true})
		}
		repo := requestAccountFailoverAccountRepo{accounts: accounts}
		group := &Group{ID: 1, Platform: PlatformOpenAI, AccountErrorFailoverEnabled: true}
		groups := requestAccountFailoverGroupRepo{groups: map[int64]*Group{1: group}}
		gateway := &GatewayService{accountRepo: repo, groupRepo: groups, settingService: settings}
		openai := &OpenAIGatewayService{accountRepo: repo, settingService: settings}
		for _, ctx := range []context.Context{
			gateway.PrepareRequestAccountFailover(context.Background(), &group.ID, "", PlatformOpenAI),
			openai.PrepareRequestAccountFailover(context.Background(), &group.ID, group, "", PlatformOpenAI),
		} {
			require.Equal(t, activeCount > 1, RequestAccountFailoverEnabled(ctx))
			require.Equal(t, activeCount-1, RequestAccountFailoverLimit(ctx, 0))
		}
		require.Equal(t, StatusDisabled, accounts[0].Status)
		require.False(t, accounts[1].Schedulable)
	}
}
