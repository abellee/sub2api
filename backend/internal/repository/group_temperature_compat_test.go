package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupTemperatureCompatPersistenceAndAuthProjection(t *testing.T) {
	ctx := context.Background()
	keyRepo, client := newAPIKeyRepoSQLite(t)
	groupRepo := newGroupRepositoryWithSQL(client, keyRepo.sql)
	cfg := service.GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}
	group := &service.Group{Name: "temperature", Platform: service.PlatformAnthropic, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 1, AnthropicTemperatureCompat: cfg}
	require.NoError(t, createGroupRecord(ctx, client, group))
	stored, err := groupRepo.GetByIDLite(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, cfg, stored.AnthropicTemperatureCompat)
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "temperature@test.invalid")
	key := &service.APIKey{UserID: user.ID, GroupID: &group.ID, Key: "sk-temperature-fixture", Name: "temperature", Status: service.StatusActive}
	require.NoError(t, keyRepo.Create(ctx, key))
	for _, cfg := range []service.GroupAnthropicTemperatureCompat{{Enabled: true, Temperature: 0}, {Enabled: true, Temperature: 0.25}, {Enabled: false, Temperature: 1},
		{Enabled: true, Remove: true, AllModels: true}, {Enabled: true, Remove: true, Models: []string{"client-*"}},
	} {
		group.AnthropicTemperatureCompat = cfg
		require.NoError(t, groupRepo.Update(ctx, group))
		auth, err := keyRepo.GetByKeyForAuth(ctx, key.Key)
		require.NoError(t, err)
		require.NotNil(t, auth.Group)
		require.Equal(t, cfg, auth.Group.AnthropicTemperatureCompat)
	}
}
