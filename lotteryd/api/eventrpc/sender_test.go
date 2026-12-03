package eventrpc

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"
	"lotteryd/api/events"
)

type scopeConnection struct {
	grpc.ClientConnInterface
	scope       events.Scope
	err         error
	reads, sent int
}

func (c *scopeConnection) Invoke(_ context.Context, method string, _, reply any, _ ...grpc.CallOption) error {
	if method == ScopeMethod {
		c.reads++
		if c.err != nil {
			return c.err
		}
		raw, _ := json.Marshal(c.scope)
		reply.(*wrapperspb.BytesValue).Value = raw
	} else {
		c.sent++
	}
	return nil
}

func TestSenderRefreshesScopeAndDoesNotUseExpiredScopeOnFailure(t *testing.T) {
	conn := &scopeConnection{scope: events.AllUsersScope()}
	var sender Sender
	e := events.Event{UserID: 2}
	send := func(wantError bool) {
		t.Helper()
		if err := sender.Send(context.Background(), conn, e); (err != nil) != wantError {
			t.Fatalf("send error = %v", err)
		}
	}
	send(false)
	send(false)
	if conn.reads != 1 || conn.sent != 2 {
		t.Fatalf("cache unused: %+v", conn)
	}
	conn.scope = events.Scope{Mode: "users", UserIDs: []int64{}}
	sender.until = time.Time{}
	send(false)
	if conn.sent != 2 {
		t.Fatal("empty selected list permitted sending")
	}
	conn.scope = events.AllUsersScope()
	sender.until = time.Time{}
	send(false)
	conn.err = errors.New("scope unavailable")
	sender.until = time.Time{}
	send(true)
	send(true)
	if conn.sent != 3 {
		t.Fatal("lookup failure reused expired all-users scope")
	}
	conn.err = nil
	conn.scope.Mode = "invalid"
	send(true)
	if conn.sent != 3 {
		t.Fatal("invalid scope permitted sending")
	}
}
