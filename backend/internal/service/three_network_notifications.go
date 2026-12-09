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
	Warning   ThreeNetworkNotice `json:"warning"`
	Starting  ThreeNetworkNotice `json:"starting"`
	Completed ThreeNetworkNotice `json:"completed"`
}

type ThreeNetworkNotifications struct {
	WarningThresholdGiB float64                  `json:"warning_threshold_gib"`
	Direct              ThreeNetworkRouteNotices `json:"direct"`
	Optimized           ThreeNetworkRouteNotices `json:"optimized"`
}

type threeNetworkNotification struct {
	Key       string     `json:"key"`
	Target    string     `json:"target,omitempty"`
	Stage     string     `json:"stage,omitempty"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Browser   bool       `json:"browser"`
	Group     bool       `json:"group"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RetryAt   time.Time  `json:"retry_at"`
}

func defaultThreeNetworkNotifications() ThreeNetworkNotifications {
	return ThreeNetworkNotifications{WarningThresholdGiB: 200}
}

func (n ThreeNetworkNotifications) validate(directThreshold float64) error {
	if math.IsNaN(n.WarningThresholdGiB) || math.IsInf(n.WarningThresholdGiB, 0) || n.WarningThresholdGiB <= 0 || n.WarningThresholdGiB > 2000000 {
		return infraerrors.BadRequest("INVALID_WARNING_THRESHOLD", "剩余流量预警阈值须大于 0，且不超过 2000000 GiB")
	}
	if (n.Direct.Warning.Browser || n.Direct.Warning.Group) && n.WarningThresholdGiB <= directThreshold {
		return infraerrors.BadRequest("INVALID_WARNING_THRESHOLD", "剩余流量预警阈值须高于直连切换阈值")
	}
	for _, route := range []ThreeNetworkRouteNotices{n.Direct, n.Optimized} {
		for _, notice := range []ThreeNetworkNotice{route.Warning, route.Starting, route.Completed} {
			if len(utf16.Encode([]rune(notice.Body))) > 350 {
				return infraerrors.BadRequest("INVALID_NOTICE_BODY", "通知内容不能超过 350 个字符")
			}
		}
	}
	return nil
}

func (state *ThreeNetworkState) queueNotification(settings ThreeNetworkNotifications, target, stage string, now time.Time) {
	route, label := settings.Direct, "主站直连"
	if target == "optimized" {
		route, label = settings.Optimized, "三网优化"
	}
	notice, labelStage := route.Completed, "切换完成"
	at := now
	if state.SwitchStartedAt != nil {
		at = *state.SwitchStartedAt
	}
	key := fmt.Sprintf("three-network:%s:%s:%d", target, stage, at.UnixNano())
	facts := fmt.Sprintf("已切换为%s。DNS 缓存和已有连接可能稍后生效。", label)
	var expires *time.Time
	if stage == "starting" {
		notice, labelStage = route.Starting, "开始切换"
		facts = fmt.Sprintf("正在切换为%s，完成后以切换结果为准。", label)
	} else if stage == "warning" {
		notice, labelStage = route.Warning, "流量预警"
		key = fmt.Sprintf("three-network:%s:quota-warning:%d", target, state.Quota.NextResetAt.Unix())
		facts = fmt.Sprintf("剩余流量 %.2f GiB，已低于预警阈值 %g GiB。", state.Quota.RemainingBytes/(1<<30), settings.WarningThresholdGiB)
		expires = &state.Quota.NextResetAt
	}
	if !notice.Browser && !notice.Group {
		return
	}
	body := strings.TrimSpace(notice.Body)
	if body != "" {
		body += "\n"
	}
	state.PendingNotifications = append(state.PendingNotifications, threeNetworkNotification{
		Key: key, Target: target, Stage: stage, Title: "线路" + labelStage + " · " + label, Body: body + facts,
		Browser: notice.Browser, Group: notice.Group, ExpiresAt: expires, RetryAt: now,
	})
}

func (state *ThreeNetworkState) planQuotaWarning(settings ThreeNetworkNotifications, now time.Time) {
	if state.Mode != "optimized" || state.DirectUntilReset != 0 ||
		(!settings.Direct.Warning.Browser && !settings.Direct.Warning.Group) ||
		!state.Quota.NextResetAt.After(now) || state.QuotaWarningCycle == state.Quota.NextResetAt.Unix() ||
		state.Quota.RemainingBytes >= settings.WarningThresholdGiB*(1<<30) {
		return
	}
	state.queueNotification(settings, "direct", "warning", now)
	state.QuotaWarningCycle = state.Quota.NextResetAt.Unix()
}

func (s *ThreeNetworkOptimizationService) deliverNotifications(ctx context.Context, state *ThreeNetworkState, settings ThreeNetworkNotifications, now time.Time) error {
	if len(state.PendingNotifications) == 0 {
		return nil
	}
	pending := make([]threeNetworkNotification, 0, len(state.PendingNotifications))
	for _, notice := range state.PendingNotifications {
		// Old time predictions must not be delivered under the new quota rule.
		if notice.Stage == "" && strings.Contains(notice.Key, ":warning:") {
			continue
		}
		if notice.ExpiresAt != nil && !now.Before(*notice.ExpiresAt) {
			continue
		}
		if notice.Stage == "warning" && (state.Mode != "optimized" || state.DirectUntilReset != 0 || state.Quota.RemainingBytes >= settings.WarningThresholdGiB*(1<<30)) {
			continue
		}
		if notice.Stage == "starting" && state.SwitchTarget != notice.Target {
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
