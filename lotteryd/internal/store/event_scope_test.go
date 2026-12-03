package store_test

import (
	"context"
	"reflect"
	"testing"

	"lotteryd/api/events"
	"lotteryd/internal/store/storetest"
)

func TestGameplayScopePersistsAndDefaultsToAllUsers(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	scope, err := st.GetEventScope(ctx)
	if err != nil || !reflect.DeepEqual(scope, events.AllUsersScope()) {
		t.Fatalf("default scope: %+v %v", scope, err)
	}
	for _, want := range []events.Scope{{Mode: "users", UserIDs: []int64{2}}, {Mode: "users", UserIDs: []int64{}}, events.AllUsersScope()} {
		if err = st.SetEventScope(ctx, want); err != nil {
			t.Fatal(err)
		}
		scope, err = st.GetEventScope(ctx)
		if err != nil || !reflect.DeepEqual(scope, want) {
			t.Fatalf("saved scope: %+v %v, want %+v", scope, err, want)
		}
	}
	if err = st.SetEventScope(ctx, events.Scope{Mode: "invalid"}); err == nil {
		t.Fatal("accepted invalid scope")
	}
}
