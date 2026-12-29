//go:build linux

package service

import (
	"encoding/json"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOAuthIPv6DynamicInterface(t *testing.T) {
	if os.Getenv("SUB2API_IPV6_TEST_NETNS") != "dynamic" {
		t.Skip("requires isolated v6test0")
	}
	ctx := t.Context()
	now := time.Now().UTC()
	p, f := testOAuthIPv6Pool(t, `{"strategy":"key"}`)
	f.rows = append(f.rows, OAuthIPv6Account{ID: 3, Type: AccountTypeAPIKey, Pool: json.RawMessage(`{"strategy":"session"}`)})
	p.net = linuxIPv6Network{}
	configureIPv6Test(t, p, OAuthIPv6PoolSettings{Scope: "all", CIDR: "2001:db8:1234::/64", Interface: "v6test0", IntervalMinutes: 60, InitialSize: 3, MinFree: 2, GrowBy: 2, IdleMinutes: 1, MaxSize: 5})
	check := func(after time.Duration, want int) {
		require.NoError(t, p.reconcile(ctx, now.Add(after)))
		snap, err := p.net.snapshot(ctx)
		require.NoError(t, err)
		require.Len(t, snap.owned, want)
		require.True(t, snap.assigned[netip.MustParseAddr("2001:db8:1234::1")])
	}
	check(0, 3)
	var previous string
	for _, row := range f.rows {
		a := ipv6TestAccount(row)
		ip, release := p.acquire(WithOAuthIPv6Session(ctx, a, 2, "chat"), a.ID, row.Pool)
		require.NotEmpty(t, ip)
		require.NotEqual(t, previous, ip)
		release()
		previous = ip
	}
	require.Len(t, p.wake, 1)
	check(10*time.Second, 5)
	check(2*time.Minute, 3)
	f.rows = nil
	check(3*time.Minute, 0)
}
