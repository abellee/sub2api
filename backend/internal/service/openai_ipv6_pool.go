package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	ipv6Shared   = "shared"
	ipv6Session  = "session"
	ipv6Rotation = "rotation"
)

type oauthIPv6Config struct {
	Strategy        string `json:"strategy"`
	Owner           int64  `json:"owner,omitempty"`
	CIDR            string `json:"cidr"`
	Interface       string `json:"interface,omitempty"`
	IntervalMinutes int    `json:"interval_minutes,omitempty"`
	BatchSize       int    `json:"batch_size"`
}

var ipv6DeviceName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$`)

func decodeOAuthIPv6Config(value any) (oauthIPv6Config, error) {
	c := oauthIPv6Config{IntervalMinutes: 60, BatchSize: 100}
	data, err := json.Marshal(value)
	if err != nil || json.Unmarshal(data, &c) != nil {
		return c, errors.New("请填写 IPv6 网段、轮换间隔和每批数量")
	}
	c.Owner = 0
	if c.Strategy == ipv6Shared {
		c.BatchSize = 1
	} else if c.Strategy == ipv6Session {
		c.IntervalMinutes = 0
	}
	return c, nil
}

func parseOAuthIPv6Config(value any) (oauthIPv6Config, error) {
	c, err := decodeOAuthIPv6Config(value)
	if err != nil {
		return c, err
	}
	switch c.Strategy {
	case ipv6Shared, ipv6Rotation:
		if c.IntervalMinutes < 1 || c.IntervalMinutes > 43200 {
			return c, errors.New("轮换间隔应为 1–43200 分钟")
		}
	case ipv6Session:
		if c.BatchSize < 2 {
			return c, errors.New("按会话分配至少需要 2 个 IPv6 地址")
		}
	default:
		return c, errors.New("请选择 IPv6 分配策略")
	}
	c.Interface = strings.TrimSpace(c.Interface)
	if c.BatchSize < 1 || c.BatchSize > 1000 {
		return c, errors.New("IPv6 地址数应为 1–1000")
	}
	if c.Interface != "" && (!ipv6DeviceName.MatchString(c.Interface) || c.Interface == "lo") {
		return c, errors.New("请填写有效的出口网卡名，或留空自动选择")
	}
	prefix, err := netip.ParsePrefix(strings.TrimSpace(c.CIDR))
	if err != nil || prefix.Bits() < 3 || !netip.MustParsePrefix("2000::/3").Contains(prefix.Addr()) {
		return c, errors.New("请填写公网 IPv6 网段，例如 2001:db8:1234::/64")
	}
	// Reserve the subnet address and prepare the new batch before releasing the old one.
	needed := c.BatchSize
	if c.IntervalMinutes > 0 {
		needed *= 2
	}
	if 1<<min(128-prefix.Bits(), 16) <= needed {
		return c, errors.New("网段空间不足，请扩大网段或减少地址数。定时轮换需同时容纳新旧两批")
	}
	c.CIDR = prefix.Masked().String()
	return c, nil
}

type OAuthIPv6Account struct {
	ID    int64
	Fixed string
	Pool  json.RawMessage
}

type ipv6PlanReader interface {
	OAuthIPv6Accounts(context.Context) ([]OAuthIPv6Account, error)
}

type ipv6Batch struct {
	Config    oauthIPv6Config
	Addresses []ipv6Address
	Last      time.Time
}

// Only addresses recorded by this gateway are candidates for removal.
type ipv6State struct {
	Batches []ipv6Batch
	Retired []ipv6Address
}

type ipv6Network interface {
	snapshot(context.Context) (ipv6Snapshot, error)
	defaultDevice(context.Context) (string, error)
	add(context.Context, ipv6Address) error
	ready(context.Context, []ipv6Address) error
	busy(context.Context) (map[netip.Addr]bool, error)
	remove(context.Context, ipv6Address) error
}

type oauthIPv6Pool struct {
	mu       sync.Mutex
	assigned map[int64]*ipv6Batch
	sessions map[netip.Addr]ipv6SessionLease
	refs     map[netip.Addr]int
	// Only the worker writes state and modifies the network.
	state  ipv6State
	file   string
	net    ipv6Network
	source ipv6PlanReader
	cancel context.CancelFunc
	done   chan struct{}
}

type ipv6SessionLease struct {
	account int64
	key     string
	last    time.Time
}

type oauthIPv6SessionKey struct{}

// WithOAuthIPv6Session carries the existing scheduling identity across HTTP and WS retries.
func WithOAuthIPv6Session(ctx context.Context, a *Account, apiKeyID int64, hash string) context.Context {
	if a == nil || a.Extra[OpenAIIPv6PoolKey] == nil || hash == "" {
		return ctx
	}
	return context.WithValue(ctx, oauthIPv6SessionKey{}, isolateOpenAISessionID(apiKeyID, hash))
}

// Called with mu held. Only a new lease needs a fresh kernel socket check.
func (p *oauthIPv6Pool) sessionIP(id int64, key string, pool []ipv6Address, busy map[netip.Addr]bool) netip.Addr {
	now := time.Now()
	var free netip.Addr
	for _, a := range pool {
		lease, ok := p.sessions[a.IP]
		if ok && key != "" && lease.account == id && lease.key == key {
			return a.IP
		}
		if busy != nil && !free.IsValid() && !busy[a.IP] && p.refs[a.IP] == 0 && (!ok || now.Sub(lease.last) >= openaiStickySessionTTL) {
			free = a.IP
		}
	}
	if free.IsValid() {
		if key == "" {
			delete(p.sessions, free)
		} else {
			p.sessions[free] = ipv6SessionLease{account: id, key: key, last: now}
		}
	}
	return free
}

func (p *oauthIPv6Pool) acquire(ctx context.Context, id int64, raw any) (string, func()) {
	if p == nil {
		return "", nil
	}
	cfg, err := decodeOAuthIPv6Config(raw)
	if err != nil {
		return "", nil
	}
	if cfg.Strategy == ipv6Shared {
		cfg.Owner = id
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	b := p.assigned[id]
	if b == nil || b.Config != cfg {
		return "", nil
	}
	ip := b.Addresses[0].IP
	if cfg.Strategy != ipv6Shared {
		session, _ := ctx.Value(oauthIPv6SessionKey{}).(string)
		ip = p.sessionIP(id, session, b.Addresses, nil)
		if !ip.IsValid() {
			// Other leases and even the batch can change while ss is running.
			p.mu.Unlock()
			busy, err := p.inUse(ctx)
			p.mu.Lock()
			b = p.assigned[id]
			if err != nil || b == nil || b.Config != cfg {
				return "", nil
			}
			ip = p.sessionIP(id, session, b.Addresses, busy)
			if !ip.IsValid() {
				return "", nil
			}
		}
	}
	p.refs[ip]++
	return ip.String(), func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.refs[ip]--
		if p.refs[ip] == 0 {
			delete(p.refs, ip)
			if lease, ok := p.sessions[ip]; ok {
				lease.last = time.Now()
				p.sessions[ip] = lease
			}
		}
	}
}

func startOAuthIPv6Pool(source ipv6PlanReader) *oauthIPv6Pool {
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		dir = "./data"
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &oauthIPv6Pool{
		refs:     make(map[netip.Addr]int),
		sessions: make(map[netip.Addr]ipv6SessionLease),
		file:     filepath.Join(dir, "oauth-ipv6.json"),
		net:      linuxIPv6Network{},
		source:   source,
		cancel:   cancel,
		done:     make(chan struct{}),
	}
	go func() {
		defer close(p.done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		loaded := false
		lastErr := ""
		for {
			task, stop := context.WithTimeout(ctx, 90*time.Second)
			var err error
			if !loaded {
				err = p.load()
				loaded = err == nil
			}
			if err == nil {
				err = p.reconcile(task, time.Now().UTC())
			}
			stop()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if lastErr != err.Error() {
					slog.Warn("IPv6 rotation", "error", err)
				}
				lastErr = err.Error()
			} else {
				lastErr = ""
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return p
}

func (p *oauthIPv6Pool) load() error {
	data, err := os.ReadFile(p.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &p.state)
}

func (p *oauthIPv6Pool) save() error {
	data, err := json.Marshal(p.state)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(p.file), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p.file), ".ipv6-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), p.file)
}

func (p *oauthIPv6Pool) reconcile(ctx context.Context, now time.Time) error {
	rows, err := p.source.OAuthIPv6Accounts(ctx)
	if err != nil {
		return err
	}
	groups := make(map[oauthIPv6Config][]int64)
	fixed := make(map[netip.Addr]bool)
	var problems []error
	for _, a := range rows {
		if a.Fixed != "" {
			if ip, e := netip.ParseAddr(a.Fixed); e == nil {
				fixed[ip] = true
			}
		} else if len(a.Pool) > 0 {
			cfg, e := parseOAuthIPv6Config(a.Pool)
			if e != nil {
				problems = append(problems, fmt.Errorf("account %d: %w", a.ID, e))
				continue
			}
			if cfg.Strategy == ipv6Shared {
				cfg.Owner = a.ID
			}
			groups[cfg] = append(groups[cfg], a.ID)
		}
	}
	if len(groups)+len(p.state.Batches)+len(p.state.Retired) == 0 {
		return errors.Join(problems...)
	}
	snap, err := p.net.snapshot(ctx)
	if err != nil {
		return err
	}
	busy, err := p.inUse(ctx)
	if err != nil {
		return err
	}
	for ip := range busy {
		snap.assigned[ip] = true
	}
	for ip := range fixed {
		snap.assigned[ip] = true
	}
	old := map[oauthIPv6Config]ipv6Batch{}
	for _, b := range p.state.Batches {
		old[b.Config] = b
		for _, a := range b.Addresses {
			snap.assigned[a.IP] = true
		}
	}
	for _, a := range p.state.Retired {
		snap.assigned[a.IP] = true
	}
	// Retry cleanup before starting more work if the last attempt failed.
	if err = p.cleanup(ctx, snap, fixed, busy); err != nil {
		return err
	}
	next := ipv6State{Retired: slices.Clone(p.state.Retired)}
	assigned := make(map[int64]*ipv6Batch)
	var added []ipv6Address
	changed := false
	for cfg, ids := range groups {
		b, exists := old[cfg]
		valid := exists && len(b.Addresses) == cfg.BatchSize
		for _, a := range b.Addresses {
			if !snap.owned[a] || snap.failed[a] || snap.tentative[a] || !snap.devices[a.Device] || fixed[a.IP] {
				valid = false
				break
			}
		}
		if !valid || (cfg.IntervalMinutes > 0 && !now.Before(b.Last.Add(time.Duration(cfg.IntervalMinutes)*time.Minute))) {
			addresses, e := p.prepare(ctx, cfg, snap)
			added = append(added, addresses...)
			if e != nil {
				problems = append(problems, fmt.Errorf("account %d: %w", ids[0], e))
				next.Retired = append(next.Retired, addresses...)
				changed = changed || len(addresses) > 0
				if !valid {
					continue
				}
			} else {
				next.Retired = append(next.Retired, b.Addresses...)
				b = ipv6Batch{Config: cfg, Addresses: addresses, Last: now}
				changed = true
			}
		}
		delete(old, cfg)
		next.Batches = append(next.Batches, b)
		for _, id := range ids {
			assigned[id] = &b
		}
	}
	for _, b := range old {
		next.Retired = append(next.Retired, b.Addresses...)
		changed = true
	}
	if changed {
		previous := p.state
		p.state = next
		if err = p.save(); err != nil {
			p.state = previous
			p.state.Retired = append(p.state.Retired, added...)
			return errors.Join(err, p.cleanup(ctx, snap, fixed, busy))
		}
	}
	// Stop issuing retired addresses before checking leases and kernel sockets.
	p.mu.Lock()
	p.assigned = assigned
	for _, a := range p.state.Retired {
		delete(p.sessions, a.IP)
	}
	p.mu.Unlock()
	if changed && len(p.state.Retired) > 0 {
		busy, err := p.inUse(ctx)
		if err != nil {
			return errors.Join(err, errors.Join(problems...))
		}
		problems = append(problems, p.cleanup(ctx, snap, fixed, busy))
	}
	return errors.Join(problems...)
}

func (p *oauthIPv6Pool) prepare(ctx context.Context, cfg oauthIPv6Config, snapshot ipv6Snapshot) ([]ipv6Address, error) {
	dev := cfg.Interface
	if dev == "" {
		var err error
		dev, err = p.net.defaultDevice(ctx)
		if err != nil {
			return nil, err
		}
	}
	if len(p.state.Batches) == 0 && len(p.state.Retired) == 0 {
		if err := p.save(); err != nil {
			return nil, err
		}
	}
	if !snapshot.devices[dev] {
		return nil, fmt.Errorf("IPv6 出口网卡 %s 不存在或未启用", dev)
	}
	prefix := netip.MustParsePrefix(cfg.CIDR)
	blocked := snapshot.assigned
	blocked[prefix.Addr()] = true
	next := make([]ipv6Address, 0, cfg.BatchSize)
	// Start at a random host and visit each candidate at most once. This also
	// finds the last free addresses in a nearly full small subnet.
	b := prefix.Addr().As16()
	off := prefix.Bits() / 8
	_, _ = rand.Read(b[off:])
	b[off] = prefix.Addr().As16()[off] | (b[off] >> (prefix.Bits() % 8))
	start := netip.AddrFrom16(b)
	for ip := start; len(next) < cfg.BatchSize; {
		if !blocked[ip] {
			a := ipv6Address{ip, dev}
			if err := p.net.add(ctx, a); err != nil {
				return next, err
			}
			blocked[ip] = true
			snapshot.owned[a] = true
			next = append(next, a)
		}
		ip = ip.Next()
		if !prefix.Contains(ip) {
			ip = prefix.Addr()
		}
		if ip == start {
			break
		}
	}
	if len(next) != cfg.BatchSize {
		return next, errors.New("网段内没有足够的空闲 IPv6 地址")
	}
	return next, p.net.ready(ctx, next)
}

// Check refs first so a request finishing between the two checks is protected.
func (p *oauthIPv6Pool) inUse(ctx context.Context) (map[netip.Addr]bool, error) {
	p.mu.Lock()
	active := slices.Collect(maps.Keys(p.refs))
	p.mu.Unlock()
	busy, err := p.net.busy(ctx)
	if err != nil {
		return nil, err
	}
	for _, ip := range active {
		busy[ip] = true
	}
	return busy, nil
}

func (p *oauthIPv6Pool) cleanup(ctx context.Context, snapshot ipv6Snapshot, fixed, busy map[netip.Addr]bool) error {
	old := p.state.Retired
	if len(old) == 0 {
		return nil
	}
	remaining := make([]ipv6Address, 0, len(old))
	var first error
	for _, a := range old {
		if !snapshot.owned[a] {
			continue
		}
		if fixed[a.IP] || busy[a.IP] {
			remaining = append(remaining, a)
			continue
		}
		if err := p.net.remove(ctx, a); err != nil {
			if first == nil {
				first = err
			}
			remaining = append(remaining, a)
		}
	}
	if !slices.Equal(old, remaining) {
		p.state.Retired = remaining
		return errors.Join(first, p.save())
	}
	return first
}
