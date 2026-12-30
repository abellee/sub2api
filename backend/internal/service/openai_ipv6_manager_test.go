//go:build linux

package service

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIPv6ManagerRollingGateways(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p, fixture := testOAuthIPv6Pool(t, `{"strategy":"key"}`)
	limits := defaultOAuthIPv6PoolSettings()
	limits.CIDR = "2001:db8:100::/64"
	limits.InitialSize = 100
	limits.MinFree = 1
	m := &ipv6Manager{pool: p, prefix: netip.MustParsePrefix(limits.CIDR), device: "eth0"}
	socket := filepath.Join(t.TempDir(), "pool.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	go func() {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			go m.handle(ctx, c)
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	a, b := &oauthIPv6Pool{socket: socket}, &oauthIPv6Pool{socket: socket}
	now := time.Now()
	plan := ipv6Update{At: now, Settings: limits, Accounts: fixture.rows}
	require.NoError(t, a.syncRemote(ctx, plan))
	row := fixture.rows[0]
	for _, network := range []struct{ cidr, dev string }{{"2001:db8:200::/64", ""}, {"", "eth1"}, {"", ""}} {
		bad := plan
		bad.Settings.CIDR, bad.Settings.Interface = network.cidr, network.dev
		require.Error(t, b.syncRemote(ctx, bad))
	}
	stale := plan
	stale.At = now.Add(-time.Second)
	stale.Accounts = nil
	require.NoError(t, b.syncRemote(ctx, stale))
	caller := context.WithValue(ctx, oauthIPv6SessionKey{}, ipv6Caller{keyID: 2})
	ip, release := a.acquire(caller, row.ID, row.Pool)
	require.NotEmpty(t, ip)
	other, release2 := b.acquire(caller, row.ID, row.Pool)
	require.Equal(t, ip, other)
	require.NotNil(t, release2)
	status, err := (&OpenAIGatewayService{oauthIPv6: b}).IPv6PoolStatus(ctx)
	require.NoError(t, err)
	require.Len(t, status.Addresses, 100)
	require.Equal(t, ip, status.Addresses[0].IP.String())
	require.Equal(t, 2, status.Addresses[0].Requests)
	require.Equal(t, int64(2), status.Addresses[0].Key)
	require.Equal(t, 2, status.Addresses[0].Clients[0].Requests)
	release()
	plan.Accounts = nil
	plan.At = time.Now()
	require.NoError(t, b.syncRemote(ctx, plan))
	require.Len(t, fixture.addresses, 1)
	require.True(t, fixture.addresses[ipv6Address{netip.MustParseAddr(ip), "eth0"}])
	release2()
	require.Eventually(t, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.refs) == 0
	}, time.Second, 5*time.Millisecond)
	plan.At = time.Now()
	require.NoError(t, a.syncRemote(ctx, plan))
	require.Empty(t, fixture.addresses)
	require.NoError(t, listener.Close())
	missed, done := b.acquire(caller, row.ID, row.Pool)
	require.Empty(t, missed)
	require.Nil(t, done)
}

func TestIPv6ManagerRejectsForeignState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pool.json")
	data, err := json.Marshal(ipv6State{Retired: []ipv6Address{{netip.MustParseAddr("2001:db8:2::1"), "eth0"}}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	require.ErrorContains(t, ServeIPv6Manager(t.Context(), nil, path, "2001:db8:1::/64", "eth0"), "outside allowed network")
}
