package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type mediaSettlementKeyRepo struct {
	APIKeyRepository
	key *APIKey
}

func (r mediaSettlementKeyRepo) GetByID(_ context.Context, id int64) (*APIKey, error) {
	if id != r.key.ID {
		return nil, ErrAPIKeyNotFound
	}
	return r.key, nil
}

func TestMediaSettlementKeyAfterGroupChange(t *testing.T) {
	ctx := context.Background()
	current := &Group{ID: 98, RateMultiplier: 3}
	original := &Group{ID: 170, Platform: PlatformOpenAI, RateMultiplier: 1}
	key := &APIKey{ID: 2, UserID: 2, User: &User{ID: 2}, GroupID: &current.ID, Group: current}
	keys := &APIKeyService{apiKeyRepo: mediaSettlementKeyRepo{key: key}, groupRepo: &openAIMediaPriceGroupRepoStub{group: original}}
	billingKey, err := keys.MediaSettlementKey(ctx, 2, 2, original.ID)
	require.NoError(t, err)
	require.Same(t, original, billingKey.Group)
	require.Same(t, current, key.Group)
	require.Equal(t, int64(98), *key.GroupID)

	// Only the submission group has a per-second price for this model.
	const model = "omni-1.2-flash"
	price := 0.1
	cache := newEmptyChannelCache()
	cache.pricingByGroupModel[channelModelKey{groupID: original.ID, model: model}] = &ChannelModelPricing{
		BillingMode: BillingModeVideo, Intervals: []PricingInterval{{TierLabel: "720p", PerRequestPrice: &price}},
	}
	cache.channelByGroupID[original.ID] = &Channel{ID: 34, Status: StatusActive}
	cache.loadedAt = time.Now()
	channels := &ChannelService{}
	channels.cache.Store(cache)
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newOpenAIRecordUsageServiceForTest(logs, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.resolver = NewModelPricingResolver(channels, svc.billingService)
	err = svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID: "media_task_settle:mtask_moved", Model: model, BillingModel: model,
			VideoCount: 1, VideoDurationSeconds: 16, VideoResolution: "720p",
		},
		APIKey: billingKey, User: billingKey.User, Account: &Account{ID: 2, Platform: PlatformOpenAI},
	})
	require.NoError(t, err)
	require.NotNil(t, logs.lastLog)
	require.Equal(t, key.ID, logs.lastLog.APIKeyID)
	require.Equal(t, original.ID, *logs.lastLog.GroupID)
	require.InDelta(t, 16*price, logs.lastLog.ActualCost, 1e-10)
}

func TestMediaSettlementKeyRequiresOwnerAndOriginalGroup(t *testing.T) {
	ctx := context.Background()
	current := &Group{ID: 98}
	key := &APIKey{ID: 2, UserID: 2, User: &User{ID: 2}, GroupID: &current.ID, Group: current}
	keys := &APIKeyService{apiKeyRepo: mediaSettlementKeyRepo{key: key}}
	same, err := keys.MediaSettlementKey(ctx, 2, 2, current.ID)
	require.NoError(t, err)
	require.Same(t, key, same)
	_, err = keys.MediaSettlementKey(ctx, 2, 3, 170)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	_, err = keys.MediaSettlementKey(ctx, 0, 2, 170)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	_, err = keys.MediaSettlementKey(ctx, 2, 2, 0)
	require.ErrorIs(t, err, ErrGroupNotFound)
	for _, lookupErr := range []error{ErrGroupNotFound, context.DeadlineExceeded} {
		keys.groupRepo = &openAIMediaPriceGroupRepoStub{err: lookupErr}
		got, err := keys.MediaSettlementKey(ctx, 2, 2, 170)
		require.ErrorIs(t, err, lookupErr)
		require.Nil(t, got)
	}
}

type mediaSettlementRepo struct {
	AccountRepository
	stored []Account
}

func (r *mediaSettlementRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	for i := range r.stored {
		if r.stored[i].ID == id {
			return &r.stored[i], nil
		}
	}
	return nil, ErrAccountNotFound
}
func (r *mediaSettlementRepo) ListAllWithFilters(_ context.Context, _, _, _, _ string, groupID int64, _, _ string) ([]Account, error) {
	if groupID != 98 {
		return nil, ErrAccountNotFound
	}
	return r.stored, nil
}

func TestMediaSettlementAccount(t *testing.T) {
	ctx := context.Background()
	const fingerprint = "7f4747a7e099d3e8cb76200c300a5db7eca58de23067438bb3e995404c36f337"
	repo := &mediaSettlementRepo{stored: []Account{
		{ID: 344, Type: AccountTypeAPIKey, Schedulable: true, Credentials: map[string]any{"base_url": "https://provider.example", "api_key": "different"}},
		{ID: 1159, Type: AccountTypeAPIKey, Schedulable: false, Credentials: map[string]any{"base_url": "https://provider.example", "api_key": "fixture-key"}},
	}}
	svc := &OpenAIGatewayService{accountRepo: repo}
	// Current routing and group membership must not affect a completed task.
	account, err := svc.MediaSettlementAccount(ctx, 1159, 999, "mtask_done", "")
	require.NoError(t, err)
	require.Equal(t, int64(1159), account.ID)
	_, err = svc.MediaSettlementAccount(ctx, 999, 98, "mtask_legacy", fingerprint)
	require.ErrorIs(t, err, ErrAccountNotFound)
	account, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_legacy", fingerprint)
	require.NoError(t, err)
	require.Equal(t, int64(1159), account.ID)
	_, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_other", fingerprint)
	require.ErrorIs(t, err, ErrAccountNotFound)
	_, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_legacy", "")
	require.ErrorIs(t, err, ErrAccountNotFound)
	repo.stored[0].Credentials = repo.stored[1].Credentials
	_, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_legacy", fingerprint)
	require.ErrorContains(t, err, "multiple accounts")
}
