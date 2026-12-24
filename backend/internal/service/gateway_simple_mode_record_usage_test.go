//go:build unit

package service

import (
	"context"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestSimpleModeRecordUsageWindowOptIn(t *testing.T) {
	for _, openAI := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			for _, stream := range []bool{false, true} {
				t.Run(fmt.Sprintf("openai=%v/enabled=%v/stream=%v", openAI, enabled, stream), func(t *testing.T) {
					logs := &openAIRecordUsageLogRepoStub{inserted: true}
					billing := &openAIRecordUsageBillingRepoStub{}
					users := &openAIRecordUsageUserRepoStub{}
					subs := &openAIRecordUsageSubRepoStub{}
					key := &APIKey{ID: 1, Quota: 100, RateLimit5h: 30, Group: &Group{RateMultiplier: 1}}
					user := &User{ID: 2, Balance: 0}
					account := &Account{ID: 3, Type: AccountTypeAPIKey}
					if openAI {
						svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, users, subs, nil)
						svc.cfg.RunMode = config.RunModeSimple
						svc.cfg.SimpleModeKeyRateLimitEnabled = enabled
						err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
							Result: &OpenAIForwardResult{RequestID: "simple-request", Model: "gpt-5.1", Usage: OpenAIUsage{InputTokens: 100, OutputTokens: 20}, Stream: stream},
							APIKey: key, User: user, Account: account,
						})
						require.NoError(t, err)
					} else {
						svc := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, billing, users, subs)
						svc.cfg.RunMode = config.RunModeSimple
						svc.cfg.SimpleModeKeyRateLimitEnabled = enabled
						err := svc.RecordUsage(context.Background(), &RecordUsageInput{
							Result: &ForwardResult{RequestID: "simple-request", Model: "claude-sonnet-4", Usage: ClaudeUsage{InputTokens: 100, OutputTokens: 20}, Stream: stream},
							APIKey: key, User: user, Account: account,
						})
						require.NoError(t, err)
					}
					require.Equal(t, 1, logs.calls)
					require.Positive(t, logs.lastLog.ActualCost)
					require.Zero(t, users.deductCalls)
					require.Zero(t, subs.incrementCalls)
					if !enabled {
						require.Zero(t, billing.calls)
						return
					}
					require.Equal(t, 1, billing.calls)
					require.InDelta(t, logs.lastLog.ActualCost, billing.lastCmd.APIKeyRateLimitCost, 1e-12)
					require.Zero(t, billing.lastCmd.BalanceCost)
					require.Zero(t, billing.lastCmd.SubscriptionCost)
					require.Zero(t, billing.lastCmd.APIKeyQuotaCost)
					require.Zero(t, billing.lastCmd.AccountQuotaCost)
				})
			}
		}
	}
}

type cacheMissUsageRepo struct {
	syncIsolationBackgroundRepo
	events chan CacheMissUsage
}

func (r *cacheMissUsageRepo) ObserveCacheMissIsolation(_ context.Context, _, _, groupID int64, tokens CacheMissUsage) (int64, bool, error) {
	r.events <- tokens
	return groupID, false, nil
}
func TestCacheMissIsolationUsage(t *testing.T) {
	for _, simple := range []bool{false, true} {
		repo := &cacheMissUsageRepo{events: make(chan CacheMissUsage, 5)}
		api := &APIKeyService{groupRepo: repo}
		t.Cleanup(api.StopSyncIsolation)
		key := &APIKey{ID: 1, UserID: 2, Group: &Group{ID: 4, RateMultiplier: 1, CacheMissIsolationEnabled: true}}
		user := &User{ID: 2}
		account := &Account{ID: 3, Type: AccountTypeAPIKey}
		logs := &openAIRecordUsageLogRepoStub{}
		billing := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: false}}
		users := &openAIRecordUsageUserRepoStub{}
		subs := &openAIRecordUsageSubRepoStub{}
		gateway := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, billing, users, subs)
		openai := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, users, subs, nil)
		if simple {
			gateway.cfg.RunMode = config.RunModeSimple
			openai.cfg.RunMode = config.RunModeSimple
		}
		record := func(input int) {
			require.NoError(t, gateway.RecordUsage(t.Context(), &RecordUsageInput{
				Result: &ForwardResult{RequestID: "request", Model: "claude-sonnet-4", Usage: ClaudeUsage{InputTokens: input, OutputTokens: 1}},
				APIKey: key, User: user, Account: account, APIKeyService: api, ForceCacheBilling: true,
			}))
		}
		record(99) // duplicate
		logs.inserted = true
		billing.result.Applied = true
		record(120)
		require.NoError(t, openai.RecordUsage(t.Context(), &OpenAIRecordUsageInput{
			Result: &OpenAIForwardResult{RequestID: "hit", Model: "gpt-5.1", Usage: OpenAIUsage{InputTokens: 125, CacheReadInputTokens: 100, CacheCreation5mTokens: 20, OutputTokens: 1}},
			APIKey: key, User: user, Account: account, APIKeyService: api,
		}))
		for _, want := range []CacheMissUsage{{Input: 120}, {Input: 5, Read: 100, Creation: 20}} {
			select {
			case got := <-repo.events:
				require.Equal(t, want, got)
			case <-time.After(2 * time.Second):
				t.Fatal("missing usage observation")
			}
		}
	}
}
