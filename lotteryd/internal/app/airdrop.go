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
		title, body := "TokenFree 资源空投已抵达", n.Run.Name+" 已抵达，进入网站打开补给箱领取资源。"
		if n.Stage == "ended" {
			title = "TokenFree 空投资源已撤离"
			body = n.Run.Name + " 已撤离，请留意下一次资源补给。"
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
