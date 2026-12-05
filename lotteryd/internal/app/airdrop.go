package app

import (
	"context"
	"errors"
	"fmt"
	"lotteryd/internal/push"
	"time"
)

func (ap *App) NotifyDueAirdrops(ctx context.Context, now time.Time) error {
	if !ap.pushReady() {
		return nil
	}
	list, err := ap.Store.DueAirdropNotifications(ctx, now)
	if err != nil {
		return err
	}
	var failures []error
	for _, n := range list {
		claimed, e := ap.Store.ClaimAirdropNotification(ctx, n)
		if e != nil {
			failures = append(failures, e)
			continue
		}
		if !claimed {
			continue
		}
		title, body := "空投已开启", n.Run.Name+" 已开启，进入网站点击空投立即抽奖。"
		if n.Stage == "ended" {
			title = "空投已结束"
			body = n.Run.Name + " 已结束，期待下一次空投。"
		}
		browser := n.Channel == "browser"
		var group *push.GroupNotification
		if n.Channel == "group" {
			group = &push.GroupNotification{Body: body}
		}
		_, e = ap.Push.Notify(ctx, push.Message{Title: title, Body: body, URL: "/dashboard", DedupeKey: fmt.Sprintf("airdrop:%d:%s:%s", n.Run.ID, n.Stage, n.Channel), BrowserNotification: &browser, GroupNotification: group})
		if markErr := ap.Store.FinishAirdropNotification(ctx, n, e == nil); markErr != nil {
			failures = append(failures, markErr)
		}
		if e != nil {
			failures = append(failures, e)
		}
	}
	return errors.Join(failures...)
}
