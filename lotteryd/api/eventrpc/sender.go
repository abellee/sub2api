package eventrpc

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"
	"lotteryd/api/events"
)

const ScopeMethod = "/lotteryd.v1.EventService/GetScope"

// Sender checks scope in the async delivery worker, never in business hooks.
// Each process refreshes within one second; lookup failures do not allow sending.
type Sender struct {
	mu    sync.Mutex
	scope events.Scope
	until time.Time
}

func (s *Sender) Send(ctx context.Context, conn grpc.ClientConnInterface, e events.Event) error {
	scope, err := s.getScope(ctx, conn)
	if err != nil || !scope.Allows(e.UserID) {
		return err
	}
	return Send(ctx, conn, e)
}

func (s *Sender) getScope(ctx context.Context, conn grpc.ClientConnInterface) (events.Scope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.until) {
		return s.scope, nil
	}
	response := &wrapperspb.BytesValue{}
	if err := conn.Invoke(ctx, ScopeMethod, &emptypb.Empty{}, response); err != nil {
		return events.Scope{}, err
	}
	var scope events.Scope
	if err := json.Unmarshal(response.Value, &scope); err != nil {
		return scope, err
	}
	if err := scope.Validate(); err != nil {
		return scope, err
	}
	s.scope, s.until = scope, time.Now().Add(time.Second)
	return scope, nil
}
