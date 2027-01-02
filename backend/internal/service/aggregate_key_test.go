//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type aggregateTestGroups struct {
	GroupRepository
	rows      []Group
	latencies map[int64]float64
	metrics   map[int64]AggregateMetric
}

func (s *aggregateTestGroups) ListAggregateGroups(_ context.Context, _ []int64, _ bool) ([]Group, error) {
	return s.rows, nil
}
func (s *aggregateTestGroups) AggregateMetrics(_ context.Context, _ []int64, _ string) (map[int64]AggregateMetric, error) {
	out := make(map[int64]AggregateMetric)
	for id, ms := range s.latencies {
		out[id] = AggregateMetric{Latency: ms}
	}
	for id, m := range s.metrics {
		out[id] = m
	}
	return out, nil
}

type aggregateTestRates struct{ UserGroupRateRepository }

func (aggregateTestRates) GetByUserAndGroup(_ context.Context, _ int64, id int64) (*float64, error) {
	if id == 20 {
		rate := 0.05
		return &rate, nil
	}
	return nil, nil
}

type aggregateTestKeys struct {
	APIKeyRepository
	saved *APIKey
}

func (s *aggregateTestKeys) Create(_ context.Context, key *APIKey) error {
	key.ID = 8
	copy := *key
	s.saved = &copy
	return nil
}
func (s *aggregateTestKeys) GetByID(context.Context, int64) (*APIKey, error) {
	copy := *s.saved
	return &copy, nil
}
func (s *aggregateTestKeys) Update(_ context.Context, key *APIKey, fields APIKeyUpdateFields) error {
	if fields.Aggregate && fields.GroupID {
		s.saved = key
	}
	return nil
}

func aggregateTestGroup(id int64, rate float64, models ...string) Group {
	return Group{ID: id, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, RateMultiplier: rate, ActiveAccountCount: 1, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: models}}
}

func TestAggregateKeySaveAndAuthSnapshot(t *testing.T) {
	ctx := context.Background()
	groups := &aggregateTestGroups{rows: []Group{aggregateTestGroup(10, 0.2, "gpt-a"), aggregateTestGroup(20, 0.3, "gpt-b")}}
	user := &User{ID: 2, Status: StatusActive, Balance: 100}
	keys := new(aggregateTestKeys)
	svc := NewAPIKeyService(keys, &visibilityUserRepo{user: user}, groups, nil, nil, nil, &config.Config{})
	cfg := &AggregateKeyConfig{GroupIDs: []int64{10, 20}, Strategy: "available", Protocols: map[string]domain.AggregateRoute{
		AggregateChat: {GroupID: 10, DefaultModel: "gpt-a"}, AggregateResponses: {GroupID: 20, DefaultModel: "gpt-b"},
	}}
	primary := int64(10)
	key, err := svc.Create(ctx, user.ID, CreateAPIKeyRequest{Name: "dual", GroupID: &primary, Aggregate: cfg, Quota: 1})
	require.NoError(t, err)
	require.Equal(t, cfg, keys.saved.Aggregate)
	key.User = user
	data, err := json.Marshal(svc.snapshotFromAPIKey(ctx, key))
	require.NoError(t, err)
	var snapshot APIKeyAuthSnapshot
	require.NoError(t, json.Unmarshal(data, &snapshot))
	cached := svc.snapshotToAPIKey(key.Key, &snapshot)
	require.Equal(t, cfg, cached.Aggregate)
	routed, fallback, err := svc.ResolveAggregate(ctx, cached, GroupProtocolOpenAI, AggregateResponses, "gpt-other", false)
	require.NoError(t, err)
	require.Equal(t, int64(20), *routed.GroupID)
	require.Equal(t, "gpt-b", fallback)
	require.Equal(t, "gpt-b", routed.AggregateResponseModel("gpt-a"))
	require.Equal(t, primary, *cached.GroupID)
	require.Equal(t, key.ID, routed.ID)
	require.Equal(t, key.Quota, routed.Quota)
	_, fallback, err = svc.ResolveAggregate(ctx, cached, GroupProtocolOpenAI, AggregateChat, "gpt-a", false)
	require.NoError(t, err)
	require.Empty(t, fallback)
	_, _, err = svc.ResolveAggregate(ctx, cached, GroupProtocolGoogle, GroupProtocolGoogle, "gemini-a", false)
	require.ErrorIs(t, err, ErrAggregateModel)
	groups.rows[1].ModelAllowlist.Models = []string{"gpt-new"}
	_, _, err = svc.ResolveAggregate(ctx, cached, GroupProtocolOpenAI, AggregateResponses, "not-found", false)
	require.ErrorIs(t, err, ErrAggregateModel)
	next := int64(20)
	_, err = svc.Update(ctx, key.ID, user.ID, UpdateAPIKeyRequest{GroupID: &next})
	require.ErrorIs(t, err, ErrAggregateMode)
	edit := &AggregateKeyConfig{GroupIDs: []int64{20}, Strategy: "speed"}
	_, err = svc.Update(ctx, key.ID, user.ID, UpdateAPIKeyRequest{GroupID: &next, Aggregate: edit})
	require.NoError(t, err)
	require.Equal(t, edit, keys.saved.Aggregate)
	require.Equal(t, next, *keys.saved.GroupID)
}

func TestAggregateKeyStrategiesAndPermissions(t *testing.T) {
	ctx := context.Background()
	groups := &aggregateTestGroups{rows: []Group{aggregateTestGroup(10, 0.2, "gpt-*"), aggregateTestGroup(20, 0.4, "gpt-shared", "alias"), aggregateTestGroup(30, 0.3, "gpt-shared")}, latencies: map[int64]float64{10: 900, 20: 450, 30: 200}}
	svc := NewAPIKeyService(nil, nil, groups, &visibilitySubRepo{}, aggregateTestRates{}, nil, &config.Config{})
	primary := int64(10)
	key := &APIKey{ID: 8, UserID: 2, User: &User{ID: 2}, GroupID: &primary, Aggregate: &AggregateKeyConfig{GroupIDs: []int64{10, 20, 30}}}
	check := func(strategy, model string, want int64) {
		t.Helper()
		key.Aggregate.Strategy = strategy
		result, replacement, err := svc.ResolveAggregate(ctx, key, GroupProtocolOpenAI, AggregateChat, model, false)
		require.NoError(t, err)
		require.Empty(t, replacement)
		require.Equal(t, want, *result.GroupID)
	}
	check("rate", "gpt-shared", 20)
	check("available", "gpt-shared", 10)
	check("speed", "gpt-shared", 30)
	check("available", "alias", 20)
	groups.latencies = nil
	check("speed", "gpt-shared", 10)
	groups.rows[0].ActiveAccountCount = 0
	check("available", "gpt-shared", 20)
	groups.rows[1].IsExclusive = true
	check("rate", "gpt-shared", 30)
	groups.rows[0].RequiredProtocol = GroupProtocolAnthropic
	groups.rows[2].SubscriptionType = SubscriptionTypeSubscription
	_, _, err := svc.ResolveAggregate(ctx, key, GroupProtocolOpenAI, AggregateChat, "gpt-shared", false)
	require.ErrorIs(t, err, ErrAggregateModel)
	svc.userSubRepo = &visibilitySubRepo{subscriptions: []UserSubscription{{UserID: 2, GroupID: 30, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}}}
	check("available", "gpt-shared", 30)
	listed, _, err := svc.ResolveAggregate(ctx, key, "", "", "", true)
	require.NoError(t, err)
	require.Len(t, listed.AggregateGroups, 2)
	require.Equal(t, int64(30), listed.AggregateGroups[1].ID)
}

func TestAggregateKeyInvalidConfiguration(t *testing.T) {
	primary := int64(10)
	groups := &aggregateTestGroups{rows: []Group{aggregateTestGroup(10, 1, "gpt-a"), aggregateTestGroup(20, 1, "gpt-b")}}
	groups.rows[1].IsExclusive = true
	svc := &APIKeyService{groupRepo: groups}
	for _, cfg := range []AggregateKeyConfig{
		{GroupIDs: []int64{10, 10}, Strategy: "rate"},
		{GroupIDs: []int64{10}, Strategy: "other"},
		{GroupIDs: []int64{20}, Strategy: "available"},
		{GroupIDs: []int64{10, 20}, Strategy: "speed"},
		{GroupIDs: []int64{10, 40}, Strategy: "rate"},
		{GroupIDs: []int64{10}, Strategy: "rate", Protocols: map[string]domain.AggregateRoute{AggregateChat: {GroupID: 10, DefaultModel: "gpt-a"}}},
		{GroupIDs: []int64{10}, Strategy: "rate", Protocols: map[string]domain.AggregateRoute{AggregateChat: {GroupID: 10, DefaultModel: "gpt-b"}, AggregateResponses: {GroupID: 10, DefaultModel: "gpt-a"}}},
		{GroupIDs: []int64{10}, Strategy: "rate", Protocols: map[string]domain.AggregateRoute{AggregateChat: {GroupID: 20, DefaultModel: "gpt-b"}, AggregateResponses: {GroupID: 10, DefaultModel: "gpt-a"}}},
	} {
		_, err := svc.validateAggregate(context.Background(), &User{ID: 2}, &primary, &cfg)
		require.Error(t, err)
	}
}

type aggregateAccountRepo struct {
	AccountRepository
	accounts map[int64][]Account
}

func (r aggregateAccountRepo) ListSchedulableByGroupIDAndPlatform(_ context.Context, groupID int64, _ string) ([]Account, error) {
	return r.accounts[groupID], nil
}

type aggregateLoadCache struct {
	ConcurrencyCache
	loads   map[int64]*AccountLoadInfo
	batches [][]AccountWithConcurrency
}

func (r *aggregateLoadCache) GetAccountsLoadBatch(_ context.Context, accounts []AccountWithConcurrency) (map[int64]*AccountLoadInfo, error) {
	r.batches = append(r.batches, accounts)
	return r.loads, nil
}

func TestAggregateMediaStrategies(t *testing.T) {
	groups := &aggregateTestGroups{rows: []Group{
		aggregateTestGroup(10, 0.01, "shared"), aggregateTestGroup(20, 0.2, "shared"), aggregateTestGroup(30, 0.4, "shared"),
	}, metrics: map[int64]AggregateMetric{
		20: {Success: 1, Errors: 9, Latency: 1}, 30: {Success: 10, Latency: 9999},
	}}
	groups.rows[2].Platform = PlatformGrok
	groups.rows[2].AllowImageGeneration = true
	svc := NewAPIKeyService(nil, nil, groups, nil, nil, nil, &config.Config{})
	svc.SetAggregateMediaBinding(func(id int64) AggregateMediaBinding { return AggregateMediaBinding{Enabled: id == 20, Video: true} })
	svc.aggregateMediaGateway = &OpenAIGatewayService{billingService: NewBillingService(&config.Config{}, nil)}
	spec := VideoGenerationSpec("", 0)
	svc.aggregateMediaHistory = mediaHistoryStub{
		20: mediaTestSamples(spec, 9, 1, 400),
		30: mediaTestSamples(spec, 6, 4, 100),
	}
	seen := map[int64]string{}
	svc.aggregateAccounts = func(_ context.Context, g *Group, route, model string) ([]Account, error) {
		seen[g.ID] = route
		return []Account{{ID: g.ID, Concurrency: 5}}, nil
	}
	key := &APIKey{ID: 7, UserID: 2, User: &User{ID: 2}, GroupID: &groups.rows[0].ID, Aggregate: &AggregateKeyConfig{GroupIDs: []int64{10, 20, 30}}}
	for strategy, want := range map[string]int64{"rate": 20, "speed": 30, "available": 20} {
		key.Aggregate.Strategy = strategy
		got, replacement, err := svc.ResolveAggregate(context.Background(), key, GroupProtocolOpenAI, AggregateVideos, "shared", false)
		require.NoError(t, err)
		require.Equal(t, want, *got.GroupID, strategy)
		require.Empty(t, replacement)
		require.Empty(t, got.AggregateFallbackIDs)
		require.Equal(t, map[int64]string{20: AggregateMediaRelay, 30: AggregateVideos}, seen)
	}
}

func TestAggregateModelCapacityAndHealth(t *testing.T) {
	groups := &aggregateTestGroups{rows: []Group{
		aggregateTestGroup(10, 0.01, "gpt-shared"), aggregateTestGroup(20, 0.1, "gpt-shared"), aggregateTestGroup(30, 0.2, "gpt-shared"),
	}, metrics: map[int64]AggregateMetric{10: {Success: 100, Latency: 1}, 20: {Success: 5, Errors: 5, Latency: 200}, 30: {Success: 9, Errors: 1, Latency: 100}}}
	account := func(id int64, model string) Account {
		return Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 4, Credentials: map[string]any{"model_mapping": map[string]any{model: model}}}
	}
	repo := aggregateAccountRepo{accounts: map[int64][]Account{10: {account(1, "other")}, 20: {account(2, "gpt-shared")}, 30: {account(3, "gpt-shared")}}}
	cfg := &config.Config{}
	svc := NewAPIKeyService(nil, nil, groups, nil, nil, nil, cfg)
	svc.SetAggregateGateways(&GatewayService{cfg: cfg}, &OpenAIGatewayService{cfg: cfg, accountRepo: repo})
	cache := &aggregateLoadCache{loads: map[int64]*AccountLoadInfo{2: {CurrentConcurrency: 1}, 3: {CurrentConcurrency: 2}}}
	svc.SetConcurrencyService(NewConcurrencyService(cache))
	defaultID := int64(20)
	key := &APIKey{UserID: 2, User: &User{ID: 2}, GroupID: &defaultID, Aggregate: &AggregateKeyConfig{GroupIDs: []int64{10, 20, 30}}}
	check := func(strategy string, first, second int64) {
		t.Helper()
		key.Aggregate.Strategy = strategy
		got, _, err := svc.ResolveAggregate(context.Background(), key, GroupProtocolOpenAI, AggregateChat, "gpt-shared", false)
		require.NoError(t, err)
		require.Equal(t, first, *got.GroupID)
		require.Equal(t, []int64{second}, got.AggregateFallbackIDs)
	}
	check("rate", 20, 30)
	check("speed", 30, 20)
	require.Empty(t, cache.batches)
	check("available", 30, 20)
	require.Len(t, cache.batches, 1)
	require.Equal(t, []AccountWithConcurrency{{ID: 2, MaxConcurrency: 4}, {ID: 3, MaxConcurrency: 4}}, cache.batches[0])
	cache.loads[3].WaitingCount = 2
	check("available", 20, 30)
	cache.loads[3].WaitingCount = 0
	groups.metrics[20] = AggregateMetric{Success: 1}
	check("available", 20, 30)
	cache.loads[3].CurrentConcurrency = 0
	check("available", 30, 20)
	cache.loads[2].CurrentConcurrency = 0
	check("available", 20, 30)
	repo.accounts[30] = append(repo.accounts[30], account(4, "gpt-shared"))
	check("available", 30, 20)
}
