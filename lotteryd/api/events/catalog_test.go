package events

import (
	"slices"
	"testing"
)

func TestQQGroupJoinedCatalogIsActiveAndSupportsMembershipConditions(t *testing.T) {
	event, ok := Lookup("user.chat_group_joined")
	if !ok || event.Status != "active" || event.Name != "加入 QQ 群" || event.Group != "用户与身份" {
		t.Fatalf("missing active QQ entry event: %#v", event)
	}
	for _, field := range []string{"user_id", "chat_group_id", "chat_group_user_id", "joined_at", "bound_at"} {
		if !slices.Contains(event.Fields, field) {
			t.Fatalf("QQ entry event lacks field %s", field)
		}
	}
}

func TestQQGroupLeftCatalogIsActiveAndSupportsExitConditions(t *testing.T) {
	event, ok := Lookup("user.chat_group_left")
	if !ok || event.Status != "active" || event.Name != "退出 QQ 群" {
		t.Fatalf("missing QQ exit event: %#v", event)
	}
	for _, field := range []string{"user_id", "chat_group_user_id", "left_at"} {
		if !slices.Contains(event.Fields, field) {
			t.Fatalf("QQ exit event lacks %s", field)
		}
	}
}
