package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type ipv6Fixture struct {
	rows      []OAuthIPv6Account
	addresses map[ipv6Address]bool
	busyIPs   map[netip.Addr]bool
	addCount  int
	failAt    int
	checkErr  error
	readyErr  error
}

func (f *ipv6Fixture) OAuthIPv6Accounts(context.Context) ([]OAuthIPv6Account, error) {
	return f.rows, nil
}
func (f *ipv6Fixture) snapshot(context.Context) (ipv6Snapshot, error) {
	s := ipv6Snapshot{devices: map[string]bool{"eth0": true}, assigned: map[netip.Addr]bool{}, owned: maps.Clone(f.addresses)}
	for a := range f.addresses {
		s.assigned[a.IP] = true
	}
	return s, nil
}
func (f *ipv6Fixture) defaultDevice(context.Context) (string, error) { return "eth0", nil }
func (f *ipv6Fixture) add(_ context.Context, a ipv6Address) error {
	f.addCount++
	if f.failAt == f.addCount {
		return errors.New("add failed")
	}
	if _, ok := f.addresses[a]; ok {
		return errors.New("address exists")
	}
	f.addresses[a] = true
	return nil
}
func (f *ipv6Fixture) remove(_ context.Context, a ipv6Address) error {
	if !f.addresses[a] {
		return errors.New("not owned")
	}
	delete(f.addresses, a)
	return nil
}
func (f *ipv6Fixture) ready(context.Context, []ipv6Address) error { return f.readyErr }
func (f *ipv6Fixture) busy(context.Context) (map[netip.Addr]bool, error) {
	return maps.Clone(f.busyIPs), f.checkErr
}

func testOAuthIPv6Pool(t *testing.T, raw string) (*oauthIPv6Pool, *ipv6Fixture) {
	t.Helper()
	f := &ipv6Fixture{rows: []OAuthIPv6Account{{ID: 2, Pool: json.RawMessage(raw)}}, addresses: map[ipv6Address]bool{}, busyIPs: map[netip.Addr]bool{}}
	return &oauthIPv6Pool{net: f, source: f, file: filepath.Join(t.TempDir(), "state.json"), refs: map[netip.Addr]int{}, sessions: map[netip.Addr]ipv6SessionLease{}}, f
}

func TestOAuthIPv6PoolValidation(t *testing.T) {
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, bad := range []string{
		`{}`, `{"strategy":"shared","cidr":"2001:db8::/127"}`, `{"strategy":"shared","cidr":"2001:db8::/64","interval_minutes":0}`,
		`{"strategy":"rotation","cidr":"127.0.0.1/8"}`, `{"strategy":"rotation","cidr":"fd00::/64"}`,
		`{"strategy":"rotation","cidr":"2001:db8::/121"}`, `{"strategy":"rotation","cidr":"2001:db8::/64","interval_minutes":0}`,
		`{"strategy":"session","cidr":"2001:db8::/64","batch_size":1}`, `{"strategy":"shared","cidr":"2001:db8::/64","interface":"eth0;test"}`,
	} {
		a.Extra = map[string]any{OpenAIIPv6PoolKey: json.RawMessage(bad)}
		require.Error(t, a.validateOAuthIPv6(), bad)
	}
	a.Extra = map[string]any{OpenAIIPv6PoolKey: map[string]any{"strategy": "rotation", "cidr": " 2001:db8::1/64 "}}
	require.NoError(t, a.validateOAuthIPv6())
	cfg := a.Extra[OpenAIIPv6PoolKey].(oauthIPv6Config)
	require.Equal(t, "2001:db8::/64", cfg.CIDR)
	require.Equal(t, 100, cfg.BatchSize)
	require.Equal(t, 60, cfg.IntervalMinutes)
	a.Extra[OpenAIFixedIPv6Key] = "2001:db8::1"
	require.Error(t, a.validateOAuthIPv6())
	delete(a.Extra, OpenAIFixedIPv6Key)
	a.ProxyID = new(int64)
	require.Error(t, a.validateOAuthIPv6())
	a.ProxyID = nil
	a.Type = AccountTypeAPIKey
	require.Error(t, a.validateOAuthIPv6())
	a.Type = AccountTypeOAuth
	a.Platform = PlatformAnthropic
	require.Error(t, a.validateOAuthIPv6())
}

func TestOAuthIPv6BatchRotation(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	p, f := testOAuthIPv6Pool(t, `{"strategy":"rotation","cidr":"2001:db8::/120"}`)
	manual := ipv6Address{netip.MustParseAddr("2001:db8::1"), "eth0"}
	f.addresses[manual] = false
	f.rows = append(f.rows, OAuthIPv6Account{ID: 3, Pool: f.rows[0].Pool})
	require.NoError(t, p.reconcile(ctx, now))
	require.Len(t, f.addresses, 101)
	require.Len(t, p.state.Batches, 1)
	first := p.state.Batches[0].Addresses
	for _, a := range first {
		require.True(t, netip.MustParsePrefix("2001:db8::/120").Contains(a.IP))
	}
	require.NoError(t, p.reconcile(ctx, now.Add(59*time.Minute)))
	require.Equal(t, 100, f.addCount)
	upstream := &ipv6HTTPStub{}
	gateway := &OpenAIGatewayService{oauthIPv6: p, httpUpstream: upstream}
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAIIPv6PoolKey: f.rows[0].Pool}}
	resp, err := gateway.doOpenAIDirectHTTP(httptest.NewRequest(http.MethodGet, "https://example.test/", nil), "", a)
	require.NoError(t, err)
	httpIP := netip.MustParseAddr(upstream.ip)
	require.Equal(t, first[0].IP, httpIP)
	f.busyIPs[first[2].IP] = true
	other, closeOther := p.acquire(ctx, 3, f.rows[1].Pool)
	require.Equal(t, first[1].IP.String(), other)
	closeOther()
	f.rows = append(f.rows, OAuthIPv6Account{ID: 4, Fixed: first[1].IP.String()})
	require.NoError(t, p.reconcile(ctx, now.Add(time.Hour)))
	require.Len(t, p.state.Retired, 3)
	require.Len(t, f.addresses, 104)
	require.True(t, f.addresses[ipv6Address{httpIP, "eth0"}])
	wsCtx, release, err := gateway.bindWSIPv6(ctx, a)
	require.NoError(t, err)
	require.NotEqual(t, upstream.ip, OAuthSourceIPv6(wsCtx))
	require.NoError(t, resp.Body.Close())
	delete(f.busyIPs, first[2].IP)
	f.rows = nil
	f.checkErr = errors.New("socket list unavailable")
	require.Error(t, p.reconcile(ctx, now.Add(61*time.Minute)))
	require.Len(t, f.addresses, 104)
	f.checkErr = nil
	require.NoError(t, p.reconcile(ctx, now.Add(62*time.Minute)))
	require.Len(t, f.addresses, 2)
	require.Contains(t, f.addresses, manual)
	_, _, err = gateway.bindWSIPv6(ctx, a)
	require.ErrorIs(t, err, ErrOAuthIPv6Unavailable)
	release()
	require.NoError(t, p.reconcile(ctx, now.Add(63*time.Minute)))
	require.Equal(t, map[ipv6Address]bool{manual: false}, f.addresses)
}

func TestOAuthIPv6RotateFailureAndRestart(t *testing.T) {
	ctx := context.Background()
	p, f := testOAuthIPv6Pool(t, `{"strategy":"rotation","cidr":"2001:db8::/65","interval_minutes":5,"batch_size":4}`)
	now := time.Now().UTC()
	require.NoError(t, p.reconcile(ctx, now))
	old := maps.Clone(f.addresses)
	p.state = ipv6State{}
	p.assigned = nil
	require.NoError(t, p.load())
	require.NoError(t, p.reconcile(ctx, now.Add(time.Minute)))
	require.Equal(t, old, f.addresses)
	f.failAt = 6
	require.Error(t, p.reconcile(ctx, now.Add(5*time.Minute)))
	require.Equal(t, old, f.addresses)
	f.readyErr = errors.New("duplicate")
	require.Error(t, p.reconcile(ctx, now.Add(6*time.Minute)))
	require.Equal(t, old, f.addresses)
	require.True(t, old[p.assigned[2].Addresses[0]])
	f.readyErr = nil
	require.NoError(t, p.reconcile(ctx, now.Add(7*time.Minute)))
	require.Len(t, f.addresses, 4)
	for a := range f.addresses {
		require.False(t, old[a])
		require.True(t, netip.MustParsePrefix("2001:db8::/65").Contains(a.IP))
	}
}

func TestOAuthIPv6SessionAndShared(t *testing.T) {
	p, f := testOAuthIPv6Pool(t, `{"strategy":"session","cidr":"2001:db8::/64","batch_size":2}`)
	f.rows = append(f.rows, OAuthIPv6Account{ID: 3, Pool: json.RawMessage(`{"strategy":"shared","cidr":"2001:db8::/64","interval_minutes":15}`)})
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, p.reconcile(ctx, now))
	require.Len(t, f.addresses, 3)
	g := &OpenAIGatewayService{oauthIPv6: p, httpUpstream: &ipv6HTTPStub{}}
	bind := func(id, key int64, session string) (string, func(), error) {
		a := &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAIIPv6PoolKey: f.rows[id-2].Pool}}
		bound, done, err := g.bindWSIPv6(WithOAuthIPv6Session(ctx, a, key, session), a)
		return OAuthSourceIPv6(bound), done, err
	}
	a, done, err := bind(2, 2, "a")
	require.NoError(t, err)
	same, again, err := bind(2, 2, "a")
	require.NoError(t, err)
	require.Equal(t, a, same)
	again()
	b, closeB, err := bind(2, 2, "b")
	require.NoError(t, err)
	require.NotEqual(t, a, b)
	closeB()
	_, _, err = bind(2, 3, "a")
	require.ErrorIs(t, err, ErrOAuthIPv6Unavailable)
	done()
	ip := netip.MustParseAddr(b)
	lease := p.sessions[ip]
	lease.last = now.Add(-2 * time.Hour)
	p.sessions[ip] = lease
	f.busyIPs[ip] = true
	_, _, err = bind(2, 3, "a")
	require.ErrorIs(t, err, ErrOAuthIPv6Unavailable)
	delete(f.busyIPs, ip)
	c, closeC, err := bind(2, 3, "a")
	require.NoError(t, err)
	require.Equal(t, b, c)
	closeC()
	one, release, err := bind(3, 2, "a")
	require.NoError(t, err)
	require.NoError(t, p.reconcile(ctx, now.Add(14*time.Minute)))
	two, closeTwo, err := bind(3, 2, "b")
	require.NoError(t, err)
	closeTwo()
	require.Equal(t, one, two)
	require.Equal(t, 3, f.addCount)
	require.NoError(t, p.reconcile(ctx, now.Add(15*time.Minute)))
	three, closeThree, err := bind(3, 2, "a")
	require.NoError(t, err)
	closeThree()
	require.NotEqual(t, one, three)
	require.Len(t, f.addresses, 4)
	release()
	require.NoError(t, p.reconcile(ctx, now.Add(16*time.Minute)))
	require.Len(t, f.addresses, 3)
	delete(f.addresses, p.assigned[3].Addresses[0])
	require.NoError(t, p.reconcile(ctx, now.Add(17*time.Minute)))
	require.NotEqual(t, three, p.assigned[3].Addresses[0].IP.String())
	require.Len(t, f.addresses, 3)
}

func TestOAuthIPv6AllocationExcludesOccupied(t *testing.T) {
	for _, strategy := range []string{ipv6Session, ipv6Shared, ipv6Rotation} {
		t.Run(strategy, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC()
			p, f := testOAuthIPv6Pool(t, fmt.Sprintf(`{"strategy":"%s","cidr":"2001:db8::/125","batch_size":2}`, strategy))
			ip := func(i int) netip.Addr { return netip.MustParseAddr(fmt.Sprintf("2001:db8::%d", i)) }
			f.addresses[ipv6Address{ip(1), "eth0"}] = false
			f.busyIPs[ip(2)] = true
			p.refs[ip(3)] = 1
			f.rows = append(f.rows, OAuthIPv6Account{ID: 4, Fixed: ip(4).String()})
			f.busyIPs[ip(5)] = true
			f.checkErr = errors.New("cannot check sockets")
			require.Error(t, p.reconcile(ctx, now))
			require.Zero(t, f.addCount)
			f.checkErr = nil
			f.busyIPs[ip(6)], f.busyIPs[ip(7)] = true, true
			require.Error(t, p.reconcile(ctx, now))
			require.Zero(t, f.addCount)
			require.Nil(t, p.assigned[2])
			delete(f.busyIPs, ip(6))
			delete(f.busyIPs, ip(7))
			require.NoError(t, p.reconcile(ctx, now))
			for _, addr := range p.assigned[2].Addresses {
				require.Contains(t, []netip.Addr{ip(6), ip(7)}, addr.IP)
			}
			got, _ := p.acquire(ctx, 2, json.RawMessage(`{"strategy":"shared","cidr":"2001:db8:1::/64"}`))
			require.Empty(t, got, "do not use the previous configuration while waiting for synchronization")
		})
	}
}

func TestOAuthIPv6SystemParsing(t *testing.T) {
	s, err := parseIPv6Snapshot([]byte(`[{"ifname":"eth0","flags":["UP"],"addr_info":[
 {"local":"2001:db8::1","prefixlen":128,"noprefixroute":true,"preferred_life_time":0},
 {"local":"2001:db8::2","prefixlen":64,"preferred_life_time":4294967295}]}]`))
	require.NoError(t, err)
	require.Len(t, s.assigned, 2)
	require.Len(t, s.owned, 1)
	ips, err := parseIPv6Sockets("tcp ESTAB 0 0 [2001:db8::1]:53423 [2001:db8::2]:443\nudp UNCONN 0 0 [fe80::1%eth0]:123 [::]:*")
	require.NoError(t, err)
	require.True(t, ips[netip.MustParseAddr("2001:db8::1")])
	require.False(t, ips[netip.MustParseAddr("2001:db8::2")])
	_, err = parseIPv6Sockets("unexpected output")
	require.Error(t, err)
}
