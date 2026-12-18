//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupClassificationCreateAndUpdate(t *testing.T) {
	ctx := context.Background()
	repo := &groupRepoStubForAdmin{createID: 2}
	svc := &adminServiceImpl{groupRepo: repo}
	image, video := 0.8, 0.4
	group, err := svc.CreateGroup(ctx, &CreateGroupInput{Name: "media", Platform: PlatformGrok, RateMultiplier: 1, ImagePrice8K: &image, VideoPrice8K: &video})
	require.NoError(t, err)
	require.Equal(t, "chat", group.GroupType)
	require.Equal(t, "usage", group.GroupBillingUnit)
	repo.getByID = group
	for _, pair := range [][2]string{{"chat", "request"}, {"chat", "usage"}, {"image", "image"}, {"image", "token"}, {"video", "video"}, {"video", "token"}, {"video", "second"}} {
		_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{GroupType: &pair[0], GroupBillingUnit: &pair[1]})
		require.NoError(t, err)
		require.Equal(t, pair, [2]string{repo.updated.GroupType, repo.updated.GroupBillingUnit})
	}
	clone := cloneGroupForDuplicate(repo.updated, "copy")
	require.Equal(t, "video", clone.GroupType)
	require.Equal(t, "second", clone.GroupBillingUnit)
	require.Equal(t, image, *clone.ImagePrice8K)
	require.Equal(t, video, *clone.VideoPrice8K)
	invalid := "image"
	_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{GroupBillingUnit: &invalid})
	require.Error(t, err)
	clear, free := -1.0, 0.0
	_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{GroupType: &invalid, ImagePrice8K: &clear, VideoPrice8K: &free})
	require.NoError(t, err)
	require.Equal(t, "image", repo.updated.GroupBillingUnit)
	require.Nil(t, repo.updated.ImagePrice8K)
	require.Equal(t, free, *repo.updated.VideoPrice8K)
	_, err = svc.CreateGroup(ctx, &CreateGroupInput{Name: "bad", RateMultiplier: 1, GroupType: "image", GroupBillingUnit: "second"})
	require.Error(t, err)
}

func TestGroup8KMediaPricing(t *testing.T) {
	four, image, video := 0.3, 0.8, 0.4
	g := &Group{ID: 2, GroupType: "video", GroupBillingUnit: "second", ImagePrice4K: &four, ImagePrice8K: &image, VideoPrice8K: &video}
	key := &APIKey{ID: 2, UserID: 2, User: &User{ID: 2}, GroupID: &g.ID, Group: g}
	keys := &APIKeyService{}
	cached, used, err := keys.applyAuthCacheEntry(key.Key, &APIKeyAuthCacheEntry{Snapshot: keys.snapshotFromAPIKey(context.Background(), key)})
	require.NoError(t, err)
	require.True(t, used)
	require.Equal(t, "video", cached.Group.GroupType)
	require.Equal(t, "second", cached.Group.GroupBillingUnit)
	svc := &BillingService{}
	resolved := ResolveImageBillingSize("4K", []string{"4096x4096", "4320x7680", "8k"})
	require.Equal(t, "8K", resolved.BillingSize)
	require.Equal(t, map[string]int{"4K": 1, "8K": 2}, resolved.Breakdown)
	require.InDelta(t, 0.8, svc.CalculateImageCost("image", "7680x4320", 2, imagePriceConfigFromAPIKey(cached), 0.5).ActualCost, 1e-9)
	cached.Group.ImagePrice8K = nil
	require.Equal(t, four, svc.CalculateImageCost("image", "8K", 1, imagePriceConfigFromAPIKey(cached), 1).ActualCost)
	require.Equal(t, four, *cached.Group.GetImagePrice("8K"))
	require.InDelta(t, 2.0, svc.CalculateVideoCost("grok-imagine-video", "4320p", 2, 5, videoPriceConfigFromAPIKey(cached), 0.5).ActualCost, 1e-9)
	cached.Group.VideoModelPrices = NormalizeVideoModelPrices(map[string]map[string]float64{"grok-imagine-video": {"8K": 0.6}})
	require.InDelta(t, 3.0, svc.CalculateVideoCost("grok-imagine-video", "8K", 1, 5, cached.Group.VideoPriceConfig(), 1).ActualCost, 1e-9)
}
