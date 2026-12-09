//go:build unit

package service

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func enableThreeNetworkNotices(t *testing.T, f *threeNetworkFixture) {
	t.Helper()
	notices := defaultThreeNetworkNotifications()
	for _, route := range []*ThreeNetworkRouteNotices{&notices.Direct, &notices.Optimized} {
		route.Warning = ThreeNetworkNotice{Browser: true, Body: "流量即将不足"}
		route.Starting = ThreeNetworkNotice{Browser: true, Body: "线路正在切换"}
		route.Completed = ThreeNetworkNotice{Group: true, Body: "线路已切换"}
	}
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 1, DirectThresholdGiB: 100, Notifications: &notices})
	require.NoError(t, err)
}

func restartThreeNetwork(f *threeNetworkFixture) {
	restarted := NewThreeNetworkOptimizationService(f.repo, &plainEncryptor{}, &config.Config{ThreeNetworkOptimization: f.svc.dnsConfig}, nil, nil)
	restarted.httpClient, restarted.kiwiURL, restarted.cfURL, restarted.now = f.svc.httpClient, f.svc.kiwiURL, f.svc.cfURL, f.svc.now
	f.svc = restarted
}

func TestThreeNetworkQuotaWarningAndSwitchStages(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f)
	f.usedGiB = 1800 // Exactly 200 GiB remaining does not warn.
	f.run(t)
	require.Empty(t, f.notifications)
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1801
	f.run(t)
	require.Len(t, f.notifications, 1)
	require.Contains(t, f.notifications[0]["body"], "剩余流量 199.00 GiB")
	require.Contains(t, f.notifications[0]["body"], "预警阈值 200 GiB")
	require.Equal(t, true, f.notifications[0]["browserNotification"])
	require.NotContains(t, f.notifications[0], "groupNotification")
	require.Zero(t, f.patches)
	restartThreeNetwork(f)
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1900 // Equal to the actual switch threshold: no switch.
	f.run(t)
	require.Len(t, f.notifications, 1)
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1901
	status := f.run(t)
	require.Equal(t, "direct", status.Mode)
	require.Len(t, f.notifications, 3)
	require.Contains(t, f.notifications[1]["title"], "开始切换")
	require.Contains(t, f.notifications[2]["title"], "切换完成")
	require.Equal(t, []int{0, 0, 1}, f.notificationPatchCounts, "start must precede the DNS update")
	require.Empty(t, status.SwitchTarget)
	require.Nil(t, status.SwitchStartedAt)
	f.now = time.Unix(f.reset, 0).UTC()
	f.usedGiB = 0
	status = f.run(t)
	require.True(t, status.WaitingForReset)
	require.Len(t, f.notifications, 3, "a reset not yet confirmed must not announce a switch")
	f.now = f.now.Add(30 * time.Minute)
	f.reset = f.now.Add(30 * 24 * time.Hour).Unix()
	status = f.run(t)
	require.Equal(t, "optimized", status.Mode)
	require.Len(t, f.notifications, 5)
	require.Contains(t, f.notifications[3]["body"], "正在切换为三网优化")
	require.Contains(t, f.notifications[4]["body"], "已切换为三网优化")
	require.Equal(t, []int{0, 0, 1, 1, 2}, f.notificationPatchCounts)
}

func TestThreeNetworkQuotaWarningNeedsNoPreviousSample(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(time.Hour).Unix()
	enableThreeNetworkNotices(t, f)
	f.usedGiB = 1850
	f.run(t)
	require.Len(t, f.notifications, 1)
	require.Contains(t, f.notifications[0]["title"], "流量预警")
	// A subsequent cycle can warn again, even when its first sample is already low.
	f.now = f.now.Add(time.Hour)
	f.reset = f.now.Add(time.Hour).Unix()
	f.run(t)
	require.Len(t, f.notifications, 2)
}

func TestThreeNetworkNoticeFailureDoesNotHoldSwitch(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(2 * time.Hour).Unix()
	enableThreeNetworkNotices(t, f)
	f.notificationFailure, f.usedGiB = true, 1950
	status := f.run(t)
	require.Equal(t, "direct", status.Mode)
	require.NotEmpty(t, status.NotificationError)
	require.Len(t, f.notifications, 2)
	require.Len(t, status.PendingNotifications, 1)
	require.Equal(t, "completed", status.PendingNotifications[0].Stage, "never send a late start notice after completion")
	key := f.notifications[1]["dedupeKey"]
	restartThreeNetwork(f)
	f.now = f.now.Add(time.Minute)
	f.run(t)
	require.Len(t, f.notifications, 2)
	f.notificationFailure = false
	f.now = f.now.Add(4 * time.Minute)
	status = f.run(t)
	require.Len(t, f.notifications, 3)
	require.Equal(t, key, f.notifications[2]["dedupeKey"])
	require.Empty(t, status.PendingNotifications)
	require.Empty(t, status.NotificationError)
	require.Equal(t, 1, f.patches)
	raw, err := json.Marshal(status)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "push-test-secret")
}

func TestThreeNetworkStartIsNotRepeatedAfterDNSFailure(t *testing.T) {
	for _, externallyCompleted := range []bool{false, true} {
		t.Run(map[bool]string{false: "retry-update", true: "confirm-prior-update"}[externallyCompleted], func(t *testing.T) {
			f := newThreeNetworkFixture(t)
			f.reset = f.now.Add(time.Hour).Unix()
			enableThreeNetworkNotices(t, f)
			f.patchError, f.usedGiB = true, 1950
			status := f.run(t)
			require.NotEmpty(t, status.LastError)
			require.Equal(t, "direct", status.SwitchTarget)
			require.Len(t, f.notifications, 1)
			require.Contains(t, f.notifications[0]["title"], "开始切换")
			restartThreeNetwork(f)
			f.patchError = false
			if externallyCompleted {
				f.records[0].Content = f.svc.dnsConfig.DirectIP
			}
			f.now = f.now.Add(time.Minute)
			status = f.run(t)
			require.Equal(t, "direct", status.Mode)
			require.Len(t, f.notifications, 2)
			require.Contains(t, f.notifications[1]["title"], "切换完成")
			require.Empty(t, status.SwitchTarget)
		})
	}
}

func TestThreeNetworkUnsafeOrUnchangedDNSDoesNotAnnounceStart(t *testing.T) {
	f := newThreeNetworkFixture(t)
	enableThreeNetworkNotices(t, f)
	f.run(t)
	require.Empty(t, f.notifications)
	f.now = f.now.Add(time.Minute)
	f.records[0].Proxied, f.usedGiB = true, 1950
	status := f.run(t)
	require.NotEmpty(t, status.LastError)
	require.Empty(t, f.notifications)
	require.Zero(t, f.patches)
}

func TestThreeNetworkNoticeValidationAndLegacySettings(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.repo.data[threeNetworkConfigKey] = `{"encrypted_api_key":"ENC:kiwi-test-secret","interval_minutes":5,"direct_threshold_gib":500,"notifications":{"direct":{"lead_minutes":30,"warning":{"browser":true,"body":"原预警内容"}},"optimized":{"lead_minutes":45,"completed":{"group":true,"body":"已恢复"}}}}`
	status, err := f.svc.Status(context.Background())
	require.NoError(t, err)
	require.Equal(t, float64(1000), status.Notifications.WarningThresholdGiB)
	require.True(t, status.Notifications.Direct.Warning.Browser)
	require.Equal(t, "原预警内容", status.Notifications.Direct.Warning.Body)
	require.True(t, status.Notifications.Optimized.Completed.Group)
	require.False(t, status.Notifications.Direct.Starting.Browser)
	_, err = f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 500})
	require.NoError(t, err)
	require.NotContains(t, f.repo.data[threeNetworkConfigKey], "lead_minutes")
	for _, value := range []float64{0, -1, 100, math.NaN(), math.Inf(1), 2000001} {
		notices := defaultThreeNetworkNotifications()
		notices.Direct.Warning.Browser, notices.WarningThresholdGiB = true, value
		_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 100, Notifications: &notices})
		require.Error(t, err)
	}
	notices := defaultThreeNetworkNotifications()
	notices.Optimized.Starting.Body = strings.Repeat("😀", 176)
	_, err = f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 100, Notifications: &notices})
	require.Error(t, err)
}

func TestThreeNetworkObsoleteAndStaleWarningsAreDiscarded(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.reset = f.now.Add(time.Hour).Unix()
	enableThreeNetworkNotices(t, f)
	f.usedGiB, f.notificationFailure = 1850, true
	status := f.run(t)
	require.Len(t, status.PendingNotifications, 1)
	status.PendingNotifications = append(status.PendingNotifications, threeNetworkNotification{Key: "three-network:direct:warning:old", Body: "旧时间预测"})
	require.NoError(t, f.svc.saveState(context.Background(), status.ThreeNetworkState))
	f.now = f.now.Add(5 * time.Minute)
	f.usedGiB, f.notificationFailure = 1700, false
	status = f.run(t)
	require.Empty(t, status.PendingNotifications)
	require.Len(t, f.notifications, 1)
	raw, err := json.Marshal(status)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "estimated_direct_at")
}
