package app

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/push"
	"lotteryd/internal/store/storetest"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAirdropPreviewBody(t *testing.T) {
	arrival := time.Date(2026, 12, 24, 16, 30, 0, 0, time.UTC)
	for remaining, want := range map[time.Duration]string{
		100 * time.Millisecond: "1 秒", 23 * time.Second: "23 秒", 30 * time.Minute: "30 分钟",
		90 * time.Minute: "1 小时 30 分钟", 24 * time.Hour: "1 天", 25 * time.Hour: "1 天 1 小时",
	} {
		_, body := airdropPreview(lottery.AirdropConfig{Name: "冬日补给"}, arrival, remaining)
		require.Contains(t, body, "「冬日补给」约 "+want+"后抵达")
		require.Contains(t, body, "北京时间 12月25日 00:30:00")
	}
}

func TestEmberPreviewChannelsAndDisable(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	arrival := time.Now().In(lottery.Beijing()).Add(30 * time.Minute).Truncate(time.Minute)
	c := lottery.AirdropConfig{
		Name: "冬日星域", Effect: "ember-echo", Enabled: true, Mode: "once", Timing: "fixed",
		Date: arrival.Format("2006-01-02"), StartTime: arrival.Format("15:04"), EndTime: arrival.Add(time.Hour).Format("15:04"), StaySeconds: 60,
		Rewards:       &lottery.EmberRewards{Budget: 1, Ranges: []lottery.EmberRange{{Min: 1, Max: 1, Probability: 100}}},
		NotifyPreview: []string{"browser", "group"}, Audience: "users", UserIDs: []int64{2},
	}
	require.Error(t, c.Validate(), "targeted previews must not be public")
	c.Audience, c.UserIDs = "all", nil
	var err error
	save := func() { t.Helper(); c, err = s.SaveAirdrop(ctx, c); require.NoError(t, err) }
	save()
	messages := make(chan push.Message, 4)
	notifier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg push.Message
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
			return
		}
		messages <- msg
		json.NewEncoder(w).Encode(push.Result{Notified: 1})
	}))
	defer notifier.Close()
	ap := New(s, nil, Config{})
	ap.Push = push.New(notifier.URL, "test")
	require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	require.Len(t, messages, 2)
	var channels []string
	for range 2 {
		msg := <-messages
		require.Equal(t, "余烬回响预告", msg.Title)
		require.Contains(t, msg.Body, "余烬回响预告｜「冬日星域」约 ")
		require.Contains(t, msg.Body, "分钟后开启（北京时间 "+arrival.Format("1月2日 15:04:05")+"）")
		require.NotNil(t, msg.BrowserNotification)
		if *msg.BrowserNotification {
			require.Nil(t, msg.GroupNotification)
			channels = append(channels, "browser")
		} else {
			require.Equal(t, &push.GroupNotification{Body: msg.Body}, msg.GroupNotification)
			channels = append(channels, "group")
		}
	}
	require.ElementsMatch(t, c.NotifyPreview, channels)
	c.Name = "新名称"
	save()
	require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	require.Empty(t, messages)
	c.EndTime = arrival.Add(2 * time.Hour).Format("15:04")
	save()
	pending, err := s.DueAirdropNotifications(ctx, time.Now())
	require.NoError(t, err)
	require.Len(t, pending, 2)
	c.Enabled = false
	save()
	require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	require.Empty(t, messages)
}

func TestAirdropSendsSelectedStartAndEndChannelsOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	item, err := s.UpsertItem("notify-drop", "Item", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	_, err = s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Notify drop", Enabled: true, Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}, NotifyStart: []string{"browser"}, NotifyEnd: []string{"group"}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '1 minute'`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	var messages []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		messages = append(messages, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"notified":1}`))
	}))
	defer server.Close()
	ap := New(s, nil, Config{})
	ap.Push = push.New(server.URL, "test")
	for range 2 {
		require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	}
	require.Len(t, messages, 1)
	require.Equal(t, true, messages[0]["browserNotification"])
	require.NotContains(t, messages[0], "groupNotification")
	tx, err = s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET ends_at=clock_timestamp()-INTERVAL '1 second'`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	for range 2 {
		require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	}
	require.Len(t, messages, 2)
	require.Equal(t, false, messages[1]["browserNotification"])
	require.Contains(t, messages[1], "groupNotification")
	require.NotEqual(t, messages[0]["dedupeKey"], messages[1]["dedupeKey"])
}

func TestShortAirdropRetainsBothEventsAndChannelsFailIndependently(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	item, err := s.UpsertItem("short-drop", "Item", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	_, err = s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Short drop", Enabled: true, Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 1, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}, NotifyStart: []string{"browser"}, NotifyEnd: []string{"group"}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '2 seconds',ends_at=clock_timestamp()-INTERVAL '1 second'`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	var messages []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		messages = append(messages, body)
		if body["browserNotification"] == true {
			http.Error(w, "browser unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"notified":1}`))
	}))
	defer server.Close()
	ap := New(s, nil, Config{})
	ap.Push = push.New(server.URL, "test")
	require.Error(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	require.Len(t, messages, 2)
	require.Equal(t, "TokenFree 资源空投已抵达", messages[0]["title"])
	require.Equal(t, "TokenFree 空投资源已撤离", messages[1]["title"])
	require.Contains(t, messages[1], "groupNotification")
	require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	require.Len(t, messages, 2)
}

func TestTargetedAirdropNotificationOnlyAddressesSelectedUsers(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	item, err := s.UpsertItem("private-supply", "Resource", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	_, err = s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Private supply", Enabled: true, Audience: "users", UserIDs: []int64{2}, Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, NotifyStart: []string{"browser"}, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1}}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '1 minute'`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	var messages []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		messages = append(messages, body)
		_, _ = w.Write([]byte(`{"notified":1}`))
	}))
	defer server.Close()
	ap := New(s, nil, Config{})
	ap.Push = push.New(server.URL, "test")
	require.NoError(t, ap.NotifyDueAirdrops(ctx, time.Now()))
	require.Len(t, messages, 1)
	require.Equal(t, []any{float64(2)}, messages[0]["userIDs"])
	require.NotContains(t, messages[0], "groupNotification")
	require.Contains(t, messages[0]["body"], "领取资源")
	require.NotContains(t, messages[0]["body"], "中奖")
}
