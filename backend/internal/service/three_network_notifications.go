package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf16"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type ThreeNetworkNotice struct {
	Browser bool   `json:"browser"`
	Group   bool   `json:"group"`
	Body    string `json:"body"`
}

type ThreeNetworkRouteNotices struct {
	LeadMinutes int                `json:"lead_minutes"`
	Warning     ThreeNetworkNotice `json:"warning"`
	Completed   ThreeNetworkNotice `json:"completed"`
}

type ThreeNetworkNotifications struct {
	Direct    ThreeNetworkRouteNotices `json:"direct"`
	Optimized ThreeNetworkRouteNotices `json:"optimized"`
}

type threeNetworkNotification struct {
	Key       string     `json:"key"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Browser   bool       `json:"browser"`
	Group     bool       `json:"group"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RetryAt   time.Time  `json:"retry_at"`
}

func defaultThreeNetworkNotifications() ThreeNetworkNotifications {
	return ThreeNetworkNotifications{Direct: ThreeNetworkRouteNotices{LeadMinutes: 30}, Optimized: ThreeNetworkRouteNotices{LeadMinutes: 30}}
}

func (n ThreeNetworkNotifications) validate() error {
	for _, route := range []ThreeNetworkRouteNotices{n.Direct, n.Optimized} {
		if route.LeadMinutes < 1 || route.LeadMinutes > 10080 {
			return infraerrors.BadRequest("INVALID_WARNING_LEAD", "提前通知时间须为 1–10080 分钟")
		}
		for _, notice := range []ThreeNetworkNotice{route.Warning, route.Completed} {
			if len(utf16.Encode([]rune(notice.Body))) > 350 {
				return infraerrors.BadRequest("INVALID_NOTICE_BODY", "通知内容不能超过 350 个字符")
			}
		}
	}
	return nil
}

// Only samples from the same billing period can predict when the threshold is reached.
func estimateThreeNetworkDirect(state ThreeNetworkState, quota *ThreeNetworkQuota, threshold float64, now time.Time) *time.Time {
	previous := state.Quota
	if state.Mode != "optimized" || state.DirectUntilReset != 0 || previous == nil || state.LastCheckedAt == nil ||
		!previous.NextResetAt.Equal(quota.NextResetAt) || !now.Before(quota.NextResetAt) || previous.TotalBytes != quota.TotalBytes {
		return nil
	}
	elapsed := now.Sub(*state.LastCheckedAt).Seconds()
	consumed := quota.UsedBytes - previous.UsedBytes
	remaining := quota.RemainingBytes - threshold*(1<<30)
	if elapsed <= 0 || consumed <= 0 || remaining <= 0 {
		return nil
	}
	seconds := remaining / consumed * elapsed
	// A reset before the predicted threshold means no direct switch is expected this period.
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds >= quota.NextResetAt.Sub(now).Seconds() {
		return nil
	}
	at := now.Add(time.Duration(seconds * float64(time.Second)))
	return &at
}

func (state *ThreeNetworkState) queueNotification(settings ThreeNetworkNotifications, target string, warning bool, at, now time.Time) {
	route, label := settings.Direct, "主站直连"
	if target == "optimized" {
		route, label = settings.Optimized, "三网优化"
	}
	notice, stage := route.Completed, "切换完成"
	key := fmt.Sprintf("three-network:%s:completed:%d", target, now.UnixNano())
	facts := fmt.Sprintf("已切换为%s。DNS 缓存和已有连接可能稍后生效。", label)
	var expires *time.Time
	if warning {
		notice, stage = route.Warning, "切换预警"
		key = fmt.Sprintf("three-network:%s:warning:%d", target, state.Quota.NextResetAt.Unix())
		if target == "optimized" {
			key = fmt.Sprintf("three-network:%s:warning:%d", target, state.DirectUntilReset)
		}
		stamp := at.In(time.FixedZone("CST", 8*60*60)).Format("2006-01-02 15:04:05")
		facts = fmt.Sprintf("按近期流量估算，约 %d 分钟后（北京时间 %s）切换为%s；实际时间随用量变化。", int(math.Ceil(at.Sub(now).Minutes())), stamp, label)
		if target == "optimized" {
			facts = fmt.Sprintf("预计北京时间 %s 流量重置后切回三网优化，须等待重置确认。", stamp)
		}
		expires = &at
	}
	if !notice.Browser && !notice.Group {
		return
	}
	body := strings.TrimSpace(notice.Body)
	if body != "" {
		body += "\n"
	}
	state.PendingNotifications = append(state.PendingNotifications, threeNetworkNotification{
		Key: key, Title: "线路" + stage + " · " + label, Body: body + facts,
		Browser: notice.Browser, Group: notice.Group, ExpiresAt: expires, RetryAt: now,
	})
}

func (state *ThreeNetworkState) planWarnings(settings ThreeNetworkNotifications, now time.Time) {
	var at *time.Time
	var cycle *int64
	cycleID := int64(0)
	var route ThreeNetworkRouteNotices
	target := "direct"
	if state.Mode == "optimized" && state.DirectUntilReset == 0 {
		at, cycle, route = state.EstimatedDirectAt, &state.DirectWarningCycle, settings.Direct
		cycleID = state.Quota.NextResetAt.Unix()
	} else if state.Mode == "direct" && state.DirectUntilReset > now.Unix() {
		reset := time.Unix(state.DirectUntilReset, 0).UTC()
		at, cycle, route, target = &reset, &state.OptimizedWarningCycle, settings.Optimized, "optimized"
		cycleID = state.DirectUntilReset
	}
	if at == nil || (!route.Warning.Browser && !route.Warning.Group) || *cycle == cycleID {
		return
	}
	warnAt := at.Add(-time.Duration(route.LeadMinutes) * time.Minute)
	if !now.Before(warnAt) {
		state.queueNotification(settings, target, true, *at, now)
		*cycle = cycleID
	} else if state.NextCheckAt != nil && warnAt.Before(*state.NextCheckAt) {
		state.NextCheckAt = &warnAt
	}
}

func (s *ThreeNetworkOptimizationService) deliverNotifications(ctx context.Context, state *ThreeNetworkState, now time.Time) error {
	if len(state.PendingNotifications) == 0 {
		return nil
	}
	pending := make([]threeNetworkNotification, 0, len(state.PendingNotifications))
	for _, notice := range state.PendingNotifications {
		// Do not deliver a prediction after its deadline or after the route has changed.
		if notice.ExpiresAt != nil && (!now.Before(*notice.ExpiresAt) || strings.Contains(notice.Key, ":"+state.Mode+":warning:")) {
			continue
		}
		if now.Before(notice.RetryAt) {
			pending = append(pending, notice)
			continue
		}
		if err := s.sendNetworkNotification(ctx, notice); err != nil {
			state.NotificationError = err.Error()
			notice.RetryAt = now.Add(5 * time.Minute)
			pending = append(pending, notice)
		}
	}
	state.PendingNotifications = pending
	if len(pending) == 0 {
		state.NotificationError = ""
	}
	return s.saveState(ctx, *state)
}

func (s *ThreeNetworkOptimizationService) sendNetworkNotification(ctx context.Context, notice threeNetworkNotification) error {
	token := s.dnsConfig.PushToken
	if s.dnsConfig.PushTokenFile != "" {
		raw, err := os.ReadFile(s.dnsConfig.PushTokenFile)
		if err != nil {
			return errors.New("读取通知服务凭据失败")
		}
		token = strings.TrimSpace(string(raw))
	}
	if s.dnsConfig.PushURL == "" || token == "" {
		return errors.New("尚未配置通知服务地址及凭据")
	}
	payload := map[string]any{"title": notice.Title, "body": notice.Body, "url": "/", "dedupeKey": notice.Key, "browserNotification": notice.Browser}
	if notice.Group {
		payload["groupNotification"] = map[string]any{"body": notice.Body}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.dnsConfig.PushURL, "/")+"/push-api/v1/internal/notify", bytes.NewReader(raw))
	if err != nil {
		return errors.New("通知服务地址无效")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Push-Token", token)
	response, err := s.httpClient.Do(request)
	if err != nil {
		return errors.New("通知服务连接失败，稍后重试")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("通知服务发送失败（HTTP %d）", response.StatusCode)
	}
	var result struct {
		Failed int `json:"failed"`
		Group  *struct {
			Failed  int  `json:"failed"`
			Skipped bool `json:"skipped"`
		} `json:"group"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&result); err != nil {
		return errors.New("通知服务返回了无效数据")
	}
	if notice.Group && (result.Group == nil || result.Group.Skipped) {
		return errors.New("群通知未启用，请检查群通知设置")
	}
	if result.Failed > 0 || (result.Group != nil && result.Group.Failed > 0) {
		return errors.New("部分通知发送失败，请检查通知记录")
	}
	return nil
}
