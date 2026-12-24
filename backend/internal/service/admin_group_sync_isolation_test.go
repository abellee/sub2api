//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAdminGroupSyncIsolationLifecycle(t *testing.T) {
	for _, simple := range []bool{false, true} {
		repo := &groupRepoStubForAdmin{createID: 1}
		svc := &adminServiceImpl{groupRepo: repo}
		if simple {
			svc.cfg = &config.Config{RunMode: config.RunModeSimple}
		}
		group, err := svc.CreateGroup(context.Background(), &CreateGroupInput{Name: "sync", Platform: PlatformOpenAI, RateMultiplier: 1, SyncIsolationEnabled: true})
		require.NoError(t, err)
		require.True(t, repo.created.SyncIsolationEnabled)
		require.True(t, cloneGroupForDuplicate(group, "fixture").SyncIsolationEnabled)
		repo.getByID = group
		_, err = svc.UpdateGroup(context.Background(), group.ID, &UpdateGroupInput{Name: "renamed"})
		require.NoError(t, err)
		require.True(t, repo.updated.SyncIsolationEnabled, "omission preserves the setting")
		disabled := false
		_, err = svc.UpdateGroup(context.Background(), group.ID, &UpdateGroupInput{SyncIsolationEnabled: &disabled})
		require.NoError(t, err)
		require.False(t, repo.updated.SyncIsolationEnabled)
	}
}

func TestSyncIsolationSubscriptionBindingRequiresGrant(t *testing.T) {
	svc := &APIKeyService{}
	group := &Group{ID: 4, SyncIsolationSourceGroupID: 3, SubscriptionType: SubscriptionTypeSubscription, IsExclusive: true}
	user := &User{ID: 2}
	require.False(t, svc.canUserBindGroupInternal(user, group, map[int64]bool{3: true}))
	user.AllowedGroups = []int64{4}
	require.True(t, svc.canUserBindGroupInternal(user, group, map[int64]bool{3: true}))
	require.False(t, svc.canUserBindGroupInternal(user, group, nil), "a grant cannot replace an active subscription")
}

func TestAdminGroupCacheMissIsolation(t *testing.T) {
	for _, simple := range []bool{false, true} {
		repo := &groupRepoStubForAdmin{createID: 1}
		svc := &adminServiceImpl{groupRepo: repo}
		if simple {
			svc.cfg = &config.Config{RunMode: config.RunModeSimple}
		}
		in := CreateGroupInput{Name: "cache", Platform: PlatformOpenAI, RateMultiplier: 1, CacheMissIsolationEnabled: true, CacheMissIsolationRequests: 1 << 35}
		_, err := svc.CreateGroup(t.Context(), &in)
		require.Error(t, err)
		in.CacheMissIsolationInputTokens = 1 << 36
		g, err := svc.CreateGroup(t.Context(), &in)
		require.NoError(t, err)
		require.True(t, repo.created.CacheMissIsolationEnabled)
		require.Equal(t, 80.0, g.CacheMissRecoveryRate)
		require.Equal(t, int64(3), g.CacheMissRecoveryRequests)
		rate, requests := 85.5, int64(1<<34)
		in.CacheMissRecoveryRate, in.CacheMissRecoveryRequests = &rate, &requests
		g, err = svc.CreateGroup(t.Context(), &in)
		require.NoError(t, err)
		clone := cloneGroupForDuplicate(g, "other")
		require.Equal(t, rate, clone.CacheMissRecoveryRate)
		require.Equal(t, requests, clone.CacheMissRecoveryRequests)
		require.Equal(t, int64(1<<35), cloneGroupForDuplicate(g, "fixture").CacheMissIsolationRequests)
		repo.getByID = g
		_, err = svc.UpdateGroup(t.Context(), g.ID, &UpdateGroupInput{Name: "renamed"})
		require.NoError(t, err)
		require.True(t, repo.updated.CacheMissIsolationEnabled)
		require.Equal(t, int64(1<<36), repo.updated.CacheMissIsolationInputTokens)
		require.Equal(t, rate, repo.updated.CacheMissRecoveryRate)
		require.Equal(t, requests, repo.updated.CacheMissRecoveryRequests)
		for _, bad := range []float64{0, -1, 100.01} {
			_, err = svc.UpdateGroup(t.Context(), g.ID, &UpdateGroupInput{CacheMissRecoveryRate: &bad})
			require.Error(t, err)
		}
		zero := int64(0)
		_, err = svc.UpdateGroup(t.Context(), g.ID, &UpdateGroupInput{CacheMissRecoveryRequests: &zero})
		require.Error(t, err)
		_, err = svc.UpdateGroup(t.Context(), g.ID, &UpdateGroupInput{CacheMissIsolationRequests: &zero})
		require.Error(t, err)
	}
}
