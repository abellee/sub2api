package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAggregateKeyPersistence(t *testing.T) {
	ctx := context.Background()
	repo, client := newAPIKeyRepoSQLite(t)
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "aggregate@example.test")
	g, err := client.Group.Create().SetName("aggregate").SetPlatform(service.PlatformOpenAI).SetStatus(service.StatusActive).SetSubscriptionType(service.SubscriptionTypeStandard).SetRateMultiplier(1).Save(ctx)
	require.NoError(t, err)
	key := &service.APIKey{UserID: user.ID, Name: "aggregate", Key: "local-aggregate", Status: service.StatusActive, GroupID: &g.ID, Aggregate: &domain.AggregateKey{GroupIDs: []int64{g.ID}, Strategy: "speed", Protocols: map[string]domain.AggregateRoute{service.AggregateResponses: {GroupID: g.ID, DefaultModel: "gpt-a"}}}}
	require.NoError(t, repo.Create(ctx, key))
	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, key.Aggregate, got.Aggregate)
	key.Aggregate.Strategy = "rate"
	key.Aggregate.Protocols = nil
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{Aggregate: true}))
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, key.Aggregate, got.Aggregate)
	key.Name = "renamed"
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{Name: true}))
	got, err = repo.GetByKey(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, key.Aggregate, got.Aggregate)
}
