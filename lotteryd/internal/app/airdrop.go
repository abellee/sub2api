package app

import (
	"context"
	"errors"
	"fmt"
	"lotteryd/internal/lottery"
	"lotteryd/internal/push"
	"strings"
	"time"
)

func airdropPreview(c lottery.AirdropConfig, arrival time.Time, remaining time.Duration) (string, string) {
	var parts []string
	if remaining < time.Minute {
		parts = append(parts, fmt.Sprintf("%d 秒", max(1, (remaining+time.Second-1)/time.Second)))
	} else {
		minutes := int(remaining.Round(time.Minute) / time.Minute)
		if days := minutes / 1440; days > 0 {
			parts = append(parts, fmt.Sprintf("%d 天", days))
		}
		if hours := minutes / 60 % 24; hours > 0 {
			parts = append(parts, fmt.Sprintf("%d 小时", hours))
		}
		if minutes%60 > 0 {
			parts = append(parts, fmt.Sprintf("%d 分钟", minutes%60))
		}
	}
	wait := strings.Join(parts, " ")
	at := arrival.In(lottery.Beijing()).Format("1月2日 15:04:05")
	if c.IsEmber() {
		return "余烬回响预告", fmt.Sprintf("余烬回响预告｜「%s」约 %s后开启（北京时间 %s）。", c.Name, wait, at)
	}
	return "TokenFree 空投预告", fmt.Sprintf("空投预告｜「%s」约 %s后抵达（北京时间 %s）。", c.Name, wait, at)
}

func (ap *App) NotifyDueAirdrops(ctx context.Context, now time.Time) error {
	var failures []error
	if !ap.pushReady() {
		return nil
	}
	list, err := ap.Store.DueAirdropNotifications(ctx, now)
	if err != nil {
		return err
	}
	for _, n := range list {
		c := n.Run.Config
		if n.Channel == "browser" && (lottery.NormalizeItemVisibility(c.Visibility).Mode != lottery.VisibilityAll || len(c.Conditions) > 0 || c.RepeatPolicy != "" && c.RepeatPolicy != lottery.RepeatUnlimited) {
			subscribers, e := ap.Push.ListSubscribers(ctx)
			if e != nil {
				failures = append(failures, e)
				continue
			}
			n.UserIDs = []int64{}
			for _, user := range subscribers {
				if !c.AllowsUser(user.ID) {
					continue
				}
				usage, e := ap.airdropUsage(ctx, c, user.ID, user.Email, nil)
				if e != nil {
					failures = append(failures, e)
					continue
				}
				a := c.Activity()
				eligible := a.Evaluate(usage, now).Eligible
				blocked, e := ap.Store.AirdropRepeatBlocked(ctx, c, user.ID)
				if e != nil {
					failures = append(failures, e)
					continue
				}
				if eligible && !blocked && a.Visibility.ShowsTo(user.Email, eligible) {
					n.UserIDs = append(n.UserIDs, user.ID)
				}
			}
		}
		claimed, e := ap.Store.ClaimAirdropNotification(ctx, n)
		if e != nil {
			failures = append(failures, e)
			continue
		}
		if !claimed {
			continue
		}
		title, body := "TokenFree 资源空投已抵达", n.Run.Name+" 已抵达，进入网站打开补给箱领取资源。"
		switch {
		case n.Stage == "preview":
			title, body = airdropPreview(c, n.Run.StartsAt, time.Until(n.Run.StartsAt))
		case c.IsEmber() && n.Stage == "ended":
			title, body = "余烬回响已结束", n.Run.Name+" 已结束。"
		case c.IsEmber():
			title, body = "余烬回响已开启", n.Run.Name+" 已开启，前往星域唤醒余烬。"
		case n.Stage == "ended":
			title, body = "TokenFree 空投资源已撤离", n.Run.Name+" 已撤离，请留意下一次资源补给。"
		}
		browser := n.Channel == "browser"
		var group *push.GroupNotification
		if n.Channel == "group" {
			group = &push.GroupNotification{Body: body}
		}
		_, e = ap.Push.Notify(ctx, push.Message{Title: title, Body: body, URL: "/dashboard", DedupeKey: fmt.Sprintf("airdrop:%d:%s:%s", n.Run.ID, n.Stage, n.Channel), UserIDs: n.UserIDs, BrowserNotification: &browser, GroupNotification: group})
		if markErr := ap.Store.FinishAirdropNotification(ctx, n, e == nil); markErr != nil {
			failures = append(failures, markErr)
		}
		if e != nil {
			failures = append(failures, e)
		}
	}
	return errors.Join(failures...)
}
