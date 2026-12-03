package events

import "testing"

func TestScopeRequiresExplicitMembershipAndValidIDs(t *testing.T) {
	for _, test := range []struct {
		scope Scope
		id    int64
		want  bool
	}{
		{AllUsersScope(), 2, true}, {AllUsersScope(), 0, true},
		{Scope{Mode: "users", UserIDs: []int64{2}}, 2, true},
		{Scope{Mode: "users", UserIDs: []int64{2}}, 3, false},
		{Scope{Mode: "users"}, 2, false}, {Scope{Mode: "users"}, 0, false},
		{Scope{}, 2, false},
	} {
		if got := test.scope.Allows(test.id); got != test.want {
			t.Fatalf("scope %+v user %d = %v", test.scope, test.id, got)
		}
	}
	for _, scope := range []Scope{{}, {Mode: "unknown"}, {Mode: "users", UserIDs: []int64{-1}}, {Mode: "users", UserIDs: []int64{0}}, {Mode: "users", UserIDs: []int64{9007199254740992}}, {Mode: "users", UserIDs: make([]int64, 1001)}} {
		if scope.Validate() == nil {
			t.Fatalf("accepted invalid scope: %+v", scope)
		}
	}
}
