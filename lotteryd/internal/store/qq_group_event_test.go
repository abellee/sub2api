package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestQQGroupJoinedEventRewardsOnceAndChecksGroupCondition(t *testing.T) {
	st := storetest.Open(t)
	rule := gameplayRule("QQ 群入群奖励", 5)
	rule.EventType = "user.chat_group_joined"
	rule.Conditions = []store.EventCondition{{Field: "chat_group_id", Operator: "eq", Value: "00123"}}
	saveGameplayRule(t, st, rule)
	event := gameplayEvent("qqbot:user2:00123:member")
	event.Type = rule.EventType
	event.Data = map[string]string{"chat_group_id": "00123", "chat_group_user_id": "00098", "joined_at": "2026-12-08T06:00:00Z", "bound_at": "2026-12-08T06:00:00Z"}
	for range 2 {
		receiveGameplayEvent(t, st, event)
		drainGameplayEvents(t, st)
	}
	wantGameplayPoints(t, st, 5)
	logs, err := st.EventLogs(context.Background(), rule.EventType, "", 1, 20, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, logs.Total)
	event.ID = "qqbot:user2:other:member"
	event.Data["chat_group_id"] = "other"
	receiveGameplayEvent(t, st, event)
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 5)
}

func TestQQGroupLeftEventCanTriggerAndDuplicateDoesNotRewardTwice(t *testing.T) {
	st := storetest.Open(t)
	rule := gameplayRule("QQ 群退群事件", 2)
	rule.EventType = "user.chat_group_left"
	rule.Conditions = []store.EventCondition{{Field: "chat_group_user_id", Operator: "eq", Value: "00098"}}
	saveGameplayRule(t, st, rule)
	event := gameplayEvent("qqbot:left:user2:00098")
	event.Type = rule.EventType
	event.Data = map[string]string{"chat_group_user_id": "00098", "left_at": "2026-12-08T08:00:00Z"}
	for range 2 {
		receiveGameplayEvent(t, st, event)
		drainGameplayEvents(t, st)
	}
	wantGameplayPoints(t, st, 2)
}
