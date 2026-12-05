package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/require"

	"lotteryd/internal/cache"
	"lotteryd/internal/lottery"
	"lotteryd/internal/push"
	"lotteryd/internal/store/storetest"
)

func TestEligibleActivityUserIDsFiltersParticipation(t *testing.T) {
	now := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	activity := &lottery.Activity{
		Blacklist:      []string{" ONE@Test.com "},
		ConditionMatch: lottery.MatchAll,
		Conditions: []lottery.ConditionDef{{
			Dimension:  lottery.DimensionTokenUsage,
			WindowDays: 1,
			Mode:       "total",
			Threshold:  100,
			BonusMode:  lottery.BonusNone,
		}},
	}
	usages := map[int64]*lottery.UserUsage{
		1: {UserID: 1, Email: "one@test.com", Daily: []lottery.DailyToken{{Date: "2026-09-28", TotalTokens: 150}}},
		2: {UserID: 2, Email: "two@test.com", Daily: []lottery.DailyToken{{Date: "2026-09-28", TotalTokens: 10}}},
		4: {UserID: 4, Email: "four@test.com", Daily: []lottery.DailyToken{{Date: "2026-09-28", TotalTokens: 200}}},
	}
	subscribers := []push.Subscriber{
		{ID: 1, Email: "one@test.com"},
		{ID: 2, Email: "two@test.com"},
		{ID: 3, Email: "three@test.com"},
		{ID: 4, Email: "four@test.com"},
		{ID: 1, Email: "one@test.com"},
	}
	ids := eligibleActivityUserIDs(activity, subscribers, usages, now, func(email string) bool {
		return email != "four@test.com"
	}, func(userID int64) bool {
		return userID == 4
	})
	require.Equal(t, []int64{1}, ids)
}

func TestEligibleActivityUserIDsWithoutConditionsKeepsVisibleUsers(t *testing.T) {
	activity := &lottery.Activity{ConditionMatch: lottery.MatchAll}
	ids := eligibleActivityUserIDs(activity, []push.Subscriber{
		{ID: 8, Email: "allowed@test.com"},
		{ID: 9, Email: "hidden@test.com"},
	}, nil, time.Now(), func(email string) bool {
		return email == "allowed@test.com"
	}, func(userID int64) bool {
		return false
	})
	require.Equal(t, []int64{8}, ids)
}

func TestTaskParticipationMet(t *testing.T) {
	now := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	task := &lottery.Task{
		Whitelist: []string{"one@test.com"},
		Conditions: []lottery.ConditionDef{{
			Dimension:  lottery.DimensionTokenUsage,
			WindowDays: 1,
			Mode:       "total",
			Threshold:  100,
		}},
	}
	usage := &lottery.UserUsage{UserID: 1, Email: "one@test.com", Daily: []lottery.DailyToken{{Date: "2026-09-28", TotalTokens: 150}}}
	require.True(t, taskParticipationMet(task, "one@test.com", usage, now, true))
	require.False(t, taskParticipationMet(task, "other@test.com", usage, now, true))
	require.False(t, taskParticipationMet(task, "one@test.com", usage, now, false))
	require.False(t, taskParticipationMet(task, "one@test.com", &lottery.UserUsage{Email: "one@test.com"}, now, true))
}

func TestActivityGroupCopyAllStagesIsPublic(t *testing.T) {
	activity := &lottery.Activity{Name: "双11抽奖", Description: "活动说明", Prizes: []lottery.Prize{{Name: "奖品", PrizeType: lottery.PrizeRedeemCode, Stock: 2, Value: 5, Codes: []string{"SECRET-CODE"}}}}
	want := map[string]string{
		lottery.StageBeforeStart: "开始前10分钟",
		lottery.StageStarted:     "正式开始",
		lottery.StageBeforeDraw:  "开奖前5分钟",
		lottery.StageResults:     "已开奖",
	}
	for _, stage := range lottery.AllNotifyStages() {
		t.Run(stage, func(t *testing.T) {
			text := activityGroupCopy(activity, stage)
			require.Contains(t, text, activity.Name)
			require.Contains(t, text, want[stage])
			require.NotContains(t, text, "你中奖了")
			require.NotContains(t, text, "SECRET-CODE")
			var data map[string]any
			require.NoError(t, json.Unmarshal([]byte(text), &data))
			require.Equal(t, "活动说明", data["活动说明"])
			require.NotContains(t, text, "https://")
		})
	}
}

func TestActivityGroupCopyKeepsItemQuantitySeparateFromMoney(t *testing.T) {
	activity := &lottery.Activity{Name: "道具奖", Prizes: []lottery.Prize{{Name: "护盾", PrizeType: lottery.PrizeItem, Value: 3, Stock: 2}}}
	var data map[string]any
	require.NoError(t, json.Unmarshal([]byte(activityGroupCopy(activity, lottery.StageStarted)), &data))
	prize := data["奖品"].([]any)[0].(map[string]any)
	require.EqualValues(t, 3, prize["每份道具数量"])
	require.EqualValues(t, 2, prize["数量"])
	require.NotContains(t, prize, "面额美元")
}

func TestGroupOnlyStagesBypassBrowserEligibility(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		require.Equal(t, "/push-api/v1/internal/notify", r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, false, body["browserNotification"])
		require.Equal(t, []any{}, body["userIDs"])
		group := body["groupNotification"].(map[string]any)
		require.Equal(t, true, group["generate"])
		require.Contains(t, group["body"], "艺术节抽奖")
		_ = json.NewEncoder(w).Encode(push.Result{})
	}))
	defer srv.Close()
	// No store: group-only stages must not query browser recipients or winner identities.
	ap := &App{Push: push.New(srv.URL, "test-only")}
	for _, stage := range lottery.AllNotifyStages() {
		_, err := ap.sendActivityStage(context.Background(), &lottery.Activity{ID: 1, Name: "艺术节抽奖"}, stage, time.Now(), []string{lottery.NotifyGroup})
		require.NoError(t, err)
	}
	require.Equal(t, 4, requests)
}

func TestActivitySelectedChannelsPersistAndDispatch(t *testing.T) {
	s := storetest.Open(t)
	var sent []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"users": []any{}})
			return
		}
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent = append(sent, body)
		_ = json.NewEncoder(w).Encode(push.Result{})
	}))
	defer srv.Close()
	ap := &App{Store: s, Push: push.New(srv.URL, "test-only")}
	for _, channels := range [][]string{{lottery.NotifyBrowser}, {lottery.NotifyGroup}, {lottery.NotifyBrowser, lottery.NotifyGroup}, {}} {
		now := time.Now()
		id, err := s.CreateActivity(&lottery.Activity{Name: "test", StartsAt: now.Add(-time.Minute), DrawsAt: now.Add(time.Hour), ConditionMatch: lottery.MatchAll})
		require.NoError(t, err)
		ap.SaveActivityNotify(id, []string{lottery.StageStarted}, false, channels)
		before := len(sent)
		require.NoError(t, ap.NotifyDueActivities(context.Background(), now))
		if len(channels) == 0 {
			require.Len(t, sent, before)
			continue
		}
		require.Len(t, sent, before+1)
		body := sent[len(sent)-1]
		require.Equal(t, lottery.HasNotifyChannel(channels, lottery.NotifyBrowser), body["browserNotification"])
		_, hasGroup := body["groupNotification"]
		require.Equal(t, lottery.HasNotifyChannel(channels, lottery.NotifyGroup), hasGroup)
		require.NoError(t, ap.NotifyDueActivities(context.Background(), now))
		require.Len(t, sent, before+1)
	}
}

func TestDailyNotificationChannelsReachCreatedRounds(t *testing.T) {
	s := storetest.Open(t)
	ap := New(s, nil, Config{})
	for _, channels := range [][]string{nil, {}, {lottery.NotifyGroup}} {
		cfg, err := ap.SaveDailyConfig(lottery.DailyConfig{Enabled: true, Name: "daily", DurationHours: 1, StartTime: "08:00", ConditionMatch: lottery.MatchAll, NotifyStages: []string{lottery.StageStarted}, NotifyChannels: channels, Prizes: []lottery.PrizeSpec{{Name: "prize", PrizeType: lottery.PrizeBalance, Value: 1, Stock: 1}}})
		require.NoError(t, err)
		want, err := lottery.ResolveNotifyChannels(channels)
		require.NoError(t, err)
		require.Equal(t, want, cfg.NotifyChannels)
		require.NoError(t, ap.CreateDueDailyActivity(time.Now()))
		acts, err := s.ListActivities()
		require.NoError(t, err)
		found := false
		for _, activity := range acts {
			if activity.DailyConfigID != cfg.ID {
				continue
			}
			found = true
			settings, err := s.ActivityNotificationSettings(activity.ID)
			require.NoError(t, err)
			require.Equal(t, want, settings.Channels)
			require.Equal(t, []string{lottery.StageStarted}, settings.Stages)
		}
		require.True(t, found)
	}
}

func TestDailyNotificationEditsReachBookedAndFutureRounds(t *testing.T) {
	s := storetest.Open(t)
	r := miniredis.RunT(t)
	c, err := cache.New("redis://"+r.Addr(), t.Name())
	require.NoError(t, err)
	t.Cleanup(func() { c.Close() })
	s.SetCache(c)
	ap := New(s, nil, Config{})
	cfg, err := ap.SaveDailyConfig(lottery.DailyConfig{
		Enabled: true, Name: "daily", DurationHours: 1, StartTime: "08:00", ConditionMatch: lottery.MatchAll,
		Notify: true, Prizes: []lottery.PrizeSpec{{Name: "prize", PrizeType: lottery.PrizeBalance, Value: 1, Stock: 1}},
	})
	require.NoError(t, err)
	now := time.Date(2026, 11, 15, 0, 0, 0, 0, lottery.Beijing())
	require.NoError(t, ap.CreateDueDailyActivity(now))
	acts, err := s.ListActivities()
	require.NoError(t, err)
	require.Len(t, acts, 1)
	booked := acts[0]
	require.NoError(t, s.AddParticipant(booked.ID, 7, "user@test.com", 1, 0))
	require.NoError(t, s.MarkActivityPush(booked.ID, lottery.StageBeforeStart, 5))
	settings, err := s.ListActivityNotificationSettings()
	require.NoError(t, err)
	require.Equal(t, []string{lottery.NotifyBrowser, lottery.NotifyGroup}, settings[booked.ID].Channels)

	cfg.NotifyChannels = []string{lottery.NotifyBrowser}
	cfg.NotifyStages = []string{lottery.StageStarted, lottery.StageResults}
	_, err = ap.SaveDailyConfig(cfg)
	require.NoError(t, err)
	settings, err = s.ListActivityNotificationSettings()
	require.NoError(t, err)
	require.Equal(t, cfg.NotifyChannels, settings[booked.ID].Channels)
	require.Equal(t, cfg.NotifyStages, settings[booked.ID].Stages)
	require.Equal(t, cfg.NotifyChannels, ap.GetDailyConfigs()[0].NotifyChannels)
	unchanged, err := s.GetActivity(booked.ID)
	require.NoError(t, err)
	unchanged.UpdatedAt = booked.UpdatedAt
	require.Equal(t, booked, *unchanged)
	participants, err := s.ListParticipants(booked.ID)
	require.NoError(t, err)
	require.Len(t, participants, 1)
	logs, err := s.ListActivityPushLogs()
	require.NoError(t, err)
	require.Equal(t, 5, logs[booked.ID][lottery.StageBeforeStart])

	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"users": []any{}})
			return
		}
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, true, body["browserNotification"])
		require.NotContains(t, body, "groupNotification")
		sent++
		_ = json.NewEncoder(w).Encode(push.Result{})
	}))
	defer srv.Close()
	ap.Push = push.New(srv.URL, "test-only")
	require.NoError(t, ap.NotifyDueActivities(context.Background(), booked.StartsAt))
	require.NoError(t, ap.NotifyDueActivities(context.Background(), booked.StartsAt))
	require.Equal(t, 1, sent)

	_, err = s.DrawActivity(booked.ID)
	require.NoError(t, err)
	require.NoError(t, ap.CreateDueDailyActivity(booked.DrawsAt))
	acts, err = s.ListActivities()
	require.NoError(t, err)
	require.Len(t, acts, 2)
	for _, activity := range acts {
		settings, err := s.ActivityNotificationSettings(activity.ID)
		require.NoError(t, err)
		require.Equal(t, cfg.NotifyChannels, settings.Channels)
		require.Equal(t, cfg.NotifyStages, settings.Stages)
	}
}
