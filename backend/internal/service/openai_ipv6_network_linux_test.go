//go:build linux && integration

package service

import (
	"context"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"
)

// With a veth pair, put ::2 on the peer to verify the kernel rejects duplicates.
func TestOAuthIPv6DuplicateAddress(t *testing.T) {
	if os.Getenv("SUB2API_IPV6_TEST_NETNS") != "conflict" {
		t.Skip("requires an isolated veth peer with the duplicate address")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	n := linuxIPv6Network{}
	a := ipv6Address{netip.MustParseAddr("2001:db8:1234::2"), "v6test0"}
	if err := n.add(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := n.ready(ctx, []ipv6Address{a}); err == nil {
		t.Fatal("duplicate IPv6 was accepted")
	}
	snap, err := n.snapshot(ctx)
	if err != nil || !snap.failed[a] {
		t.Fatalf("expected kernel duplicate address detection failure: %v %v", snap.failed, err)
	}
	if err = n.remove(ctx, a); err != nil {
		t.Fatal(err)
	}
}

// Run only in a disposable network namespace with a test interface.
func TestOAuthIPv6IsolatedInterface(t *testing.T) {
	if os.Getenv("SUB2API_IPV6_TEST_NETNS") != "1" {
		t.Skip("requires isolated network namespace")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	n := linuxIPv6Network{}
	a := ipv6Address{netip.MustParseAddr("2001:db8:1234::2"), "v6test0"}
	batch := make([]ipv6Address, 100)
	for i, ip := 0, a.IP; i < len(batch); i, ip = i+1, ip.Next() {
		batch[i] = ipv6Address{ip, a.Device}
		if err := n.add(ctx, batch[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := n.ready(ctx, batch); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp6", "["+a.IP.String()+"]:0")
	if err != nil {
		t.Fatal(err)
	}
	busy, err := n.busy(ctx)
	l.Close()
	if err != nil || !busy[a.IP] {
		t.Fatalf("socket missing: %v %v", busy, err)
	}
	for _, addr := range batch {
		if err = n.remove(ctx, addr); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := n.snapshot(ctx)
	if err != nil || len(snap.owned) != 0 || snap.assigned[a.IP] || !snap.assigned[netip.MustParseAddr("2001:db8:1234::1")] {
		t.Fatalf("unexpected addresses after cleanup: %v %v", snap.assigned, err)
	}
}
