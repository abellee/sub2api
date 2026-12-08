//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func enableThreeNetworkNotices(t *testing.T, f *threeNetworkFixture, interval int) {
	t.Helper()
	notices := defaultThreeNetworkNotifications()
	for _, route := range []*ThreeNetworkRouteNotices{&notices.Direct, &notices.Optimized} {
		route.Warning = ThreeNetworkNotice{Browser: true, Body: "线路即将切换"}
		route.Completed = ThreeNetworkNotice{Group: true, Body: "线路已切换"}
	}
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: interval, DirectThresholdGiB: 100, Notifications: &notices})
	require.NoError(t, err)
}

func TestThreeNetworkWarningAndCompletionDoNotDelaySwitches(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f, 1)
	f.usedGiB = 1850
	f.run(t)
	require.Empty(t, f.notifications, "one sample cannot predict consumption")
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1855
	status := f.run(t)
	require.Equal(t, f.now.Add(9*time.Minute), *status.EstimatedDirectAt)
	require.Len(t, f.notifications, 1)
	require.Contains(t, f.notifications[0]["body"], "约 9 分钟后")
	require.Equal(t, true, f.notifications[0]["browserNotification"])
	require.NotContains(t, f.notifications[0], "groupNotification")
	require.Zero(t, f.patches)
	// Restart with the same persisted state: the warning is not replayed.
	restarted := NewThreeNetworkOptimizationService(f.repo, &plainEncryptor{}, &config.Config{ThreeNetworkOptimization: f.svc.dnsConfig}, nil, nil)
	restarted.httpClient, restarted.kiwiURL, restarted.cfURL, restarted.now = f.svc.httpClient, f.svc.kiwiURL, f.svc.cfURL, f.svc.now
	f.svc = restarted
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1860
	f.run(t)
	require.Len(t, f.notifications, 1)
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1950
	status = f.run(t)
	require.Equal(t, "direct", status.Mode)
	require.Equal(t, 1, f.patches, "a sudden usage increase must still switch immediately")
	require.Len(t, f.notifications, 2)
	require.Equal(t, false, f.notifications[1]["browserNotification"])
	require.Contains(t, f.notifications[1]["groupNotification"].(map[string]any)["body"], "线路已切换")
	require.Contains(t, f.notifications[1]["body"], "已切换为主站直连")
	f.now = time.Unix(f.reset, 0).Add(-30 * time.Minute)
	f.run(t)
	require.Len(t, f.notifications, 3)
	require.Contains(t, f.notifications[2]["body"], "须等待重置确认")
	f.now = time.Unix(f.reset, 0)
	status = f.run(t)
	require.True(t, status.WaitingForReset)
	require.Len(t, f.notifications, 3)
	f.now = f.now.Add(30 * time.Minute)
	f.reset = f.now.Add(30 * 24 * time.Hour).Unix()
	f.usedGiB = 0
	status = f.run(t)
	require.Equal(t, "optimized", status.Mode)
	require.Equal(t, 2, f.patches)
	require.Len(t, f.notifications, 4)
	require.Contains(t, f.notifications[3]["body"], "已切换为三网优化")
}

func TestThreeNetworkNoticesRetryPersistentlyWithoutHoldingSwitch(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f, 1)
	f.notificationFailure = true
	f.usedGiB = 1950
	status := f.run(t)
	require.Equal(t, "direct", status.Mode)
	require.Len(t, status.PendingNotifications, 1)
	require.NotEmpty(t, status.NotificationError)
	require.Len(t, f.notifications, 1)
	key := f.notifications[0]["dedupeKey"]
	f.now = f.now.Add(time.Minute)
	status = f.run(t)
	require.NotEmpty(t, status.NotificationError)
	require.Len(t, f.notifications, 1)
	f.notificationFailure = false
	f.now = f.now.Add(4 * time.Minute)
	status = f.run(t)
	require.Len(t, f.notifications, 2)
	require.Equal(t, key, f.notifications[1]["dedupeKey"])
	require.Empty(t, status.PendingNotifications)
	require.Empty(t, status.NotificationError)
	require.Equal(t, 1, f.patches)
	raw, err := json.Marshal(status)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "push-test-secret")
}

func TestThreeNetworkFailedDNSDoesNotAnnounceCompletion(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f, 1)
	f.patchError, f.usedGiB = true, 1950
	status := f.run(t)
	require.NotEmpty(t, status.LastError)
	require.Empty(t, f.notifications)
	f.patchError = false
	f.now = f.now.Add(time.Minute)
	f.run(t)
	require.Len(t, f.notifications, 1)
	require.Contains(t, f.notifications[0]["title"], "切换完成")
}

func TestThreeNetworkWarningDeadlineOverridesQueryInterval(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f, 60)
	f.usedGiB = 1950
	f.run(t)
	f.now = f.now.Add(time.Hour)
	status := f.run(t)
	require.Equal(t, time.Unix(f.reset, 0).UTC().Add(-30*time.Minute), *status.NextCheckAt)
	f.now = *status.NextCheckAt
	f.run(t)
	require.Len(t, f.notifications, 2)
	require.Contains(t, f.notifications[1]["title"], "切换预警")
}

func TestThreeNetworkPredictionRejectsUnusableSamples(t *testing.T) {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	quota := ThreeNetworkQuota{TotalBytes: 2000 * (1 << 30), UsedBytes: 1800 * (1 << 30), RemainingBytes: 200 * (1 << 30), NextResetAt: now.Add(time.Hour)}
	previousAt := now.Add(-time.Minute)
	for _, name := range []string{"no-consumption", "counter-decreased", "new-period", "reset-before-threshold", "same-time", "already-direct"} {
		t.Run(name, func(t *testing.T) {
			previous := quota
			state := ThreeNetworkState{Mode: "optimized", Quota: &previous, LastCheckedAt: &previousAt}
			switch name {
			case "counter-decreased":
				previous.UsedBytes += 1 << 30
			case "new-period":
				previous.NextResetAt = previous.NextResetAt.Add(-time.Hour)
			case "reset-before-threshold":
				previous.UsedBytes -= 1 << 30
			case "same-time":
				state.LastCheckedAt = &now
			case "already-direct":
				state.Mode = "direct"
			}
			require.Nil(t, estimateThreeNetworkDirect(state, &quota, 100, now))
		})
	}
}

func TestThreeNetworkNoticeValidationAndLegacySettings(t *testing.T) {
	f := newThreeNetworkFixture(t)
	enableThreeNetworkNotices(t, f, 1)
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 100})
	require.NoError(t, err)
	status, err := f.svc.Status(context.Background())
	require.NoError(t, err)
	require.True(t, status.Notifications.Direct.Warning.Browser, "old clients must preserve notice settings")
	for _, change := range []func(*ThreeNetworkNotifications){
		func(n *ThreeNetworkNotifications) { n.Direct.LeadMinutes = 0 },
		func(n *ThreeNetworkNotifications) { n.Optimized.LeadMinutes = 10081 },
		func(n *ThreeNetworkNotifications) { n.Direct.Completed.Body = strings.Repeat("😀", 176) },
	} {
		notices := defaultThreeNetworkNotifications()
		change(&notices)
		_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 100, Notifications: &notices})
		require.Error(t, err)
	}
}

func TestThreeNetworkExpiredPredictionIsNotSentLater(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f, 1)
	f.usedGiB = 1850
	f.run(t)
	f.notificationFailure = true
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1890 // Predicted threshold in 15 seconds.
	status := f.run(t)
	require.Len(t, status.PendingNotifications, 1)
	f.now = f.now.Add(time.Minute)
	f.notificationFailure = false
	status = f.run(t)
	require.Empty(t, status.PendingNotifications)
	require.Len(t, f.notifications, 1, "expired prediction is not retried")
}
