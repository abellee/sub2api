package rpc

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"lotteryd/api/eventrpc"
)

func TestEventScopeRPCUsesInternalToken(t *testing.T) {
	for _, method := range []string{eventrpc.Method, eventrpc.ScopeMethod} {
		for _, test := range []struct {
			serverToken, requestToken string
			want                      codes.Code
		}{
			{"", "", codes.Unavailable},
			{"internal-test", "", codes.Unauthenticated},
			{"internal-test", "wrong", codes.Unauthenticated},
			{"internal-test", "internal-test", codes.OK},
		} {
			srv := NewServer(nil, test.serverToken)
			ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(MetaToken, test.requestToken))
			called := false
			_, err := srv.authInterceptor()(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method}, func(context.Context, any) (any, error) {
				called = true
				return nil, nil
			})
			if status.Code(err) != test.want || called != (test.want == codes.OK) {
				t.Fatalf("%s: called=%v err=%v, want %s", method, called, err, test.want)
			}
		}
	}
}
