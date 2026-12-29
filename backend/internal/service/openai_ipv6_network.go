package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

type ipv6Address struct {
	IP     netip.Addr
	Device string
}

type linuxIPv6Network struct{}

type ipv6Snapshot struct {
	devices   map[string]bool
	assigned  map[netip.Addr]bool
	owned     map[ipv6Address]bool
	tentative map[ipv6Address]bool
	failed    map[ipv6Address]bool
}

func ipv6Command(ctx context.Context, name string, args ...string) ([]byte, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("IPv6 网卡轮换需要 Linux 和 iproute2")
	}
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("%s: %s", name, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("需要 iproute2: %w", err)
	}
	return out, nil
}

func (linuxIPv6Network) defaultDevice(ctx context.Context) (string, error) {
	raw, err := ipv6Command(ctx, "ip", "-j", "-6", "route", "show", "default")
	if err != nil {
		return "", err
	}
	var routes []struct {
		Dev string `json:"dev"`
	}
	if err = json.Unmarshal(raw, &routes); err != nil {
		return "", err
	}
	dev := ""
	for _, r := range routes {
		if r.Dev == "" {
			continue
		}
		if dev != "" && dev != r.Dev {
			return "", errors.New("有多个 IPv6 出口，请指定网卡")
		}
		dev = r.Dev
	}
	if dev == "" {
		return "", errors.New("未找到 IPv6 默认路由，请检查网络或指定网卡")
	}
	return dev, nil
}

func (linuxIPv6Network) snapshot(ctx context.Context) (ipv6Snapshot, error) {
	raw, err := ipv6Command(ctx, "ip", "-j", "-6", "address", "show")
	if err != nil {
		return ipv6Snapshot{}, err
	}
	return parseIPv6Snapshot(raw)
}

func parseIPv6Snapshot(raw []byte) (ipv6Snapshot, error) {
	var links []struct {
		Name      string   `json:"ifname"`
		Flags     []string `json:"flags"`
		Addresses []struct {
			IP            netip.Addr `json:"local"`
			Bits          int        `json:"prefixlen"`
			NoPrefixRoute bool       `json:"noprefixroute"`
			Preferred     *uint32    `json:"preferred_life_time"`
			Tentative     bool       `json:"tentative"`
			Failed        bool       `json:"dadfailed"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal(raw, &links); err != nil {
		return ipv6Snapshot{}, err
	}
	snap := ipv6Snapshot{devices: map[string]bool{}, assigned: map[netip.Addr]bool{}, owned: map[ipv6Address]bool{}, tentative: map[ipv6Address]bool{}, failed: map[ipv6Address]bool{}}
	for _, link := range links {
		snap.devices[link.Name] = slices.Contains(link.Flags, "UP") && !slices.Contains(link.Flags, "LOOPBACK")
		for _, addr := range link.Addresses {
			snap.assigned[addr.IP] = true
			// A local record alone is insufficient if the operator replaced the address.
			if addr.Bits != 128 || !addr.NoPrefixRoute || addr.Preferred == nil || *addr.Preferred != 0 {
				continue
			}
			a := ipv6Address{addr.IP, link.Name}
			snap.owned[a] = true
			snap.tentative[a] = addr.Tentative
			snap.failed[a] = addr.Failed
		}
	}
	return snap, nil
}

func (linuxIPv6Network) add(ctx context.Context, a ipv6Address) error {
	// Deprecated for normal source selection. Explicit binds can still use this /128.
	_, err := ipv6Command(ctx, "ip", "-6", "address", "add", a.IP.String()+"/128", "dev", a.Device, "noprefixroute", "preferred_lft", "0")
	if err != nil {
		return fmt.Errorf("添加 IPv6 失败，请检查网卡和 NET_ADMIN 权限: %w", err)
	}
	return nil
}

func (linuxIPv6Network) remove(ctx context.Context, a ipv6Address) error {
	_, err := ipv6Command(ctx, "ip", "-6", "address", "del", a.IP.String()+"/128", "dev", a.Device)
	return err
}

func (n linuxIPv6Network) ready(ctx context.Context, addresses []ipv6Address) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		snapshot, err := n.snapshot(ctx)
		if err != nil {
			return err
		}
		waiting := false
		for _, a := range addresses {
			if !snapshot.owned[a] || snapshot.failed[a] || !snapshot.devices[a.Device] {
				return fmt.Errorf("IPv6 地址未生效或冲突: %s", a.IP)
			}
			waiting = waiting || snapshot.tentative[a]
		}
		if !waiting {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("等待 IPv6 地址生效: %w", ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (linuxIPv6Network) busy(ctx context.Context) (map[netip.Addr]bool, error) {
	// Include idle pooled sockets and connections outside this process.
	raw, err := ipv6Command(ctx, "ss", "-6", "-H", "-n", "-a", "-t", "-u")
	if err != nil {
		return nil, err
	}
	return parseIPv6Sockets(string(raw))
}

func parseIPv6Sockets(raw string) (map[netip.Addr]bool, error) {
	busy := map[netip.Addr]bool{}
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) < 6 {
			return nil, errors.New("无法识别 ss 的 IPv6 连接列表")
		}
		if strings.HasPrefix(f[4], "*:") {
			continue
		}
		local, err := netip.ParseAddrPort(f[4])
		if err != nil {
			return nil, fmt.Errorf("无法识别 IPv6 本地地址: %w", err)
		}
		busy[local.Addr().WithZone("")] = true
	}
	return busy, nil
}
