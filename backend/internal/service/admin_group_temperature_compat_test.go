//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminGroupTemperatureCompatLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := &groupRepoStubForAdmin{createID: 14}
	svc := &adminServiceImpl{groupRepo: repo}
	cfg := GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}
	created, err := svc.CreateGroup(ctx, &CreateGroupInput{Name: "temperature", Platform: PlatformAnthropic, RateMultiplier: 1, AnthropicTemperatureCompat: cfg})
	require.NoError(t, err)
	require.Equal(t, cfg, created.AnthropicTemperatureCompat)
	repo.getByID = created
	updated, err := svc.UpdateGroup(ctx, created.ID, &UpdateGroupInput{})
	require.NoError(t, err)
	require.Equal(t, cfg, updated.AnthropicTemperatureCompat, "omitted settings are preserved")
	cfg.Temperature = 0
	cfg.Remove = true
	cfg.Models = []string{" claude-* ", "CLAUDE-*", ""}
	updated, err = svc.UpdateGroup(ctx, created.ID, &UpdateGroupInput{AnthropicTemperatureCompat: &cfg})
	require.NoError(t, err)
	cfg.Models = []string{"claude-*"}
	require.Equal(t, cfg, updated.AnthropicTemperatureCompat)
	cloned := cloneGroupForDuplicate(updated, "operation")
	require.Equal(t, cfg, cloned.AnthropicTemperatureCompat)
	cloned.AnthropicTemperatureCompat.Models[0] = "other"
	require.Equal(t, "claude-*", updated.AnthropicTemperatureCompat.Models[0])
	cfg.Enabled = false
	updated, err = svc.UpdateGroup(ctx, created.ID, &UpdateGroupInput{AnthropicTemperatureCompat: &cfg})
	require.NoError(t, err)
	require.False(t, updated.AnthropicTemperatureCompat.Enabled)
	updated, err = svc.UpdateGroup(ctx, created.ID, &UpdateGroupInput{Platform: PlatformOpenAI, AnthropicTemperatureCompat: &cfg})
	require.NoError(t, err)
	require.Equal(t, GroupAnthropicTemperatureCompat{}, updated.AnthropicTemperatureCompat)
}

func TestAdminGroupTemperatureCompatRejectsInvalidValues(t *testing.T) {
	repo := &groupRepoStubForAdmin{getByID: &Group{ID: 14, Platform: PlatformAnthropic, Status: StatusActive}}
	svc := &adminServiceImpl{groupRepo: repo}
	cfg := GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1.1}
	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{Name: "temperature", Platform: PlatformAnthropic, RateMultiplier: 1, AnthropicTemperatureCompat: cfg})
	require.ErrorContains(t, err, "temperature must be between 0 and 1")
	require.Nil(t, repo.created)
	_, err = svc.UpdateGroup(context.Background(), 14, &UpdateGroupInput{AnthropicTemperatureCompat: &cfg})
	require.ErrorContains(t, err, "temperature must be between 0 and 1")
	require.Nil(t, repo.updated)
	cfg = GroupAnthropicTemperatureCompat{Enabled: true, Remove: true, Models: []string{" "}}
	_, err = svc.UpdateGroup(context.Background(), 14, &UpdateGroupInput{AnthropicTemperatureCompat: &cfg})
	require.ErrorContains(t, err, "select at least one model")
	require.Nil(t, repo.updated)
}
