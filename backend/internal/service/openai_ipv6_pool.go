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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

type OAuthIPv6Account struct {
	ID    int64
	Type  string
	Fixed string
	Pool  json.RawMessage `json:",omitempty"`
}

type ipv6PlanReader interface {
	OAuthIPv6Accounts(context.Context) ([]OAuthIPv6Account, error)
}

type ipv6PoolID struct {
	CIDR      string `json:"cidr"`
	Interface string `json:"interface"`
}

type ipv6Batch struct {
	Config    ipv6PoolID
	Addresses []ipv6Address
	Last      time.Time
	// These indexes are rebuilt from the saved leases at each synchronization.
	owners map[ipv6Owner]netip.Addr
	free   int
}

type ipv6Owner struct {
	Strategy string
	ID       int64
	Session  string `json:",omitempty"`
}

type ipv6Lease struct {
	Owner ipv6Owner
	Since time.Time
	KeyID int64
	Last  time.Time
}

type ipv6Assignment struct {
	config oauthIPv6Config
	batch  *ipv6Batch
}

// Only addresses recorded by this gateway are candidates for removal.
type ipv6State struct {
	Batches []ipv6Batch
	Retired []ipv6Address
	Leases  map[netip.Addr]ipv6Lease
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
	socket   string
	mu       sync.Mutex
	assigned map[int64]ipv6Assignment
	leases   map[netip.Addr]ipv6Lease
	refs     map[netip.Addr]int
	active   map[netip.Addr]map[ipv6Client]ipv6Activity
	retiring []ipv6Address
	synced   time.Time
	limits   OAuthIPv6PoolSettings
	wake     chan struct{}
	// Only the worker writes state and modifies the network.
	state    ipv6State
	file     string
	net      ipv6Network
	source   ipv6PlanReader
	settings *SettingService
	cancel   context.CancelFunc
	done     chan struct{}
}

type oauthIPv6SessionKey struct{}
type ipv6Caller struct {
	keyID   int64
	session string
	model   string
}

// Keep the caller's key ID even if the request carries no session ID.
func WithOAuthIPv6Session(ctx context.Context, a *Account, apiKeyID int64, hash string) context.Context {
	if a == nil || a.Extra[OpenAIIPv6PoolKey] == nil {
		return ctx
	}
	return context.WithValue(ctx, oauthIPv6SessionKey{}, ipv6Caller{keyID: apiKeyID, session: isolateOpenAISessionID(apiKeyID, hash)})
}

// The model controls eligibility only. Switching between selected brands
// must not split an existing key or session lease.
func withIPv6Model(ctx context.Context, a *Account, model string) context.Context {
	if a == nil || a.Extra[OpenAIIPv6PoolKey] == nil {
		return ctx
	}
	caller, _ := ctx.Value(oauthIPv6SessionKey{}).(ipv6Caller)
	caller.model = model
	return context.WithValue(ctx, oauthIPv6SessionKey{}, caller)
}

func (p *oauthIPv6Pool) requestGrowth() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *oauthIPv6Pool) matches(current ipv6Assignment, cfg oauthIPv6Config) bool {
	if current.batch == nil {
		return false
	}
	if p.limits.CIDR != "" {
		return current.config.Strategy == cfg.Strategy
	}
	return current.config == cfg
}

// The worker alone configures addresses. A request can only take a ready address.
func (p *oauthIPv6Pool) acquire(ctx context.Context, id int64, raw any) (string, func()) {
	if p == nil {
		return "", nil
	}
	cfg, err := decodeOAuthIPv6Config(raw)
	if err != nil {
		return "", nil
	}
	// Scheduler snapshots may outlive the database migration.
	if cfg.Strategy == "rotation" {
		cfg.Strategy = ipv6Session
	}
	caller, _ := ctx.Value(oauthIPv6SessionKey{}).(ipv6Caller)
	if p.socket != "" {
		return p.remoteAcquire(ctx, id, cfg.Strategy, caller)
	}
	return p.acquireFor(ctx, id, cfg, caller)
}

func (p *oauthIPv6Pool) acquireFor(ctx context.Context, id int64, cfg oauthIPv6Config, caller ipv6Caller) (string, func()) {
	owner := ipv6Owner{Strategy: cfg.Strategy, ID: id}
	switch cfg.Strategy {
	case ipv6Session:
		owner.Session = caller.session
		if owner.Session == "" {
			owner = ipv6Owner{}
		}
	case ipv6Key:
		owner.ID = caller.keyID
		if owner.ID <= 0 {
			owner = ipv6Owner{}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	current := p.assigned[id]
	if !p.matches(current, cfg) {
		return "", nil
	}
	b := current.batch
	ip := b.owners[owner]
	if !ip.IsValid() {
		if cfg.Strategy == ipv6Shared {
			return "", nil
		}
		// Do not hold the pool lock while checking sockets. Another request for
		// this same key/session may acquire its lease before we get the lock back.
		p.mu.Unlock()
		busy, err := p.inUse(ctx)
		p.mu.Lock()
		current = p.assigned[id]
		if err != nil || !p.matches(current, cfg) {
			return "", nil
		}
		b = current.batch
		ip = b.owners[owner]
		if !ip.IsValid() {
			for _, a := range b.Addresses {
				if _, taken := p.leases[a.IP]; !taken && p.refs[a.IP] == 0 && !busy[a.IP] {
					ip = a.IP
					break
				}
			}
			if !ip.IsValid() {
				if b.free > 0 && len(b.Addresses) < p.limits.MaxSize {
					b.free = 0
					p.requestGrowth()
				}
				return "", nil
			}
			if owner.Strategy != "" {
				b.owners[owner] = ip
				now := time.Now().UTC()
				p.leases[ip] = ipv6Lease{Owner: owner, Since: now, Last: now, KeyID: caller.keyID}
			}
			b.free--
			if b.free == p.limits.MinFree-1 && len(b.Addresses) < p.limits.MaxSize {
				p.requestGrowth()
			}
		}
	}
	p.refs[ip]++
	client := ipv6Client{Account: id, Key: caller.keyID, Session: caller.session}
	p.recordClient(ip, client)
	return ip.String(), func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.releaseClient(ip, client)
		p.refs[ip]--
		if p.refs[ip] != 0 {
			return
		}
		delete(p.refs, ip)
		if owner.Strategy == "" {
			b.free++
		}
		if lease, ok := p.leases[ip]; ok && lease.Owner.Strategy != ipv6Shared {
			lease.Last = time.Now().UTC()
			p.leases[ip] = lease
		}
	}
}

func startOAuthIPv6Pool(source ipv6PlanReader, settings *SettingService) *oauthIPv6Pool {
	socket := os.Getenv("SUB2API_IPV6_SOCKET")
	// A second local manager could reclaim leases owned by the builtin gateway.
	if socket == "" && config.GatewayOnly() {
		return nil
	}
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		dir = "./data"
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := newIPv6Pool(filepath.Join(dir, "oauth-ipv6.json"))
	p.source, p.settings, p.cancel = source, settings, cancel
	p.socket = socket
	go p.run(ctx)
	return p
}

func newIPv6Pool(file string) *oauthIPv6Pool {
	return &oauthIPv6Pool{
		refs:   make(map[netip.Addr]int),
		leases: make(map[netip.Addr]ipv6Lease),
		wake:   make(chan struct{}, 1),
		file:   file,
		net:    linuxIPv6Network{},
		done:   make(chan struct{}),
	}
}

func (p *oauthIPv6Pool) run(ctx context.Context) {
	defer close(p.done)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	loaded := p.socket != ""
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
				slog.Warn("OAuth IPv6 pool", "error", err)
			}
			lastErr = err.Error()
		} else {
			lastErr = ""
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-p.wake:
		}
	}
}

func (p *oauthIPv6Pool) load() error {
	data, err := os.ReadFile(p.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &p.state); err != nil {
		return err
	}
	p.leases = maps.Clone(p.state.Leases)
	return nil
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
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), p.file)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

type ipv6Plan struct {
	batch    ipv6Batch
	accounts map[int64]oauthIPv6Config
	shared   []int64
	hasKeys  bool
}

func (plan *ipv6Plan) keep(lease ipv6Lease, used bool, now time.Time, idle time.Duration) bool {
	o := lease.Owner
	if o.Strategy == ipv6Key {
		if !plan.hasKeys {
			return false
		}
	} else if plan.accounts[o.ID].Strategy != o.Strategy {
		return false
	}
	return o.Strategy == ipv6Shared || used || now.Sub(lease.Last) < idle
}

func (p *oauthIPv6Pool) reconcile(ctx context.Context, now time.Time) error {
	rows, err := p.source.OAuthIPv6Accounts(ctx)
	if err != nil {
		return err
	}
	limits, err := p.settings.GetOAuthIPv6PoolSettings(ctx)
	if err != nil {
		return err
	}
	if p.socket != "" {
		return p.syncRemote(ctx, ipv6Update{At: now, Accounts: rows, Settings: limits})
	}
	return p.applyPlan(ctx, now, rows, limits)
}

func (p *oauthIPv6Pool) applyPlan(ctx context.Context, now time.Time, rows []OAuthIPv6Account, limits OAuthIPv6PoolSettings) error {
	defer func() {
		p.mu.Lock()
		p.retiring = slices.Clone(p.state.Retired)
		p.mu.Unlock()
	}()
	groups := map[ipv6PoolID]*ipv6Plan{}
	fixed := map[netip.Addr]bool{}
	var problems []error
	var defaultDev string
	for _, row := range rows {
		if row.Fixed != "" {
			if ip, e := netip.ParseAddr(row.Fixed); e == nil {
				fixed[ip] = true
			}
			continue
		}
		if len(row.Pool) == 0 || !limits.appliesTo(row.Type) {
			continue
		}
		cfg, e := parseOAuthIPv6Config(row.Pool)
		if e != nil {
			problems = append(problems, fmt.Errorf("account %d: %w", row.ID, e))
			continue
		}
		if limits.CIDR != "" {
			cfg.CIDR, cfg.Interface = limits.CIDR, limits.Interface
			if cfg.Strategy == ipv6Shared {
				cfg.IntervalMinutes = limits.IntervalMinutes
			}
		} else if cfg.CIDR == "" {
			problems = append(problems, fmt.Errorf("account %d: IPv6 subnet not configured", row.ID))
			continue
		}
		dev := cfg.Interface
		if dev == "" {
			if defaultDev == "" {
				var err error
				defaultDev, err = p.net.defaultDevice(ctx)
				if err != nil {
					return err
				}
			}
			dev = defaultDev
		}
		k := ipv6PoolID{cfg.CIDR, dev}
		plan := groups[k]
		if plan == nil {
			plan = &ipv6Plan{batch: ipv6Batch{Config: k}, accounts: map[int64]oauthIPv6Config{}}
			groups[k] = plan
		}
		plan.accounts[row.ID] = cfg
		if cfg.Strategy == ipv6Shared {
			plan.shared = append(plan.shared, row.ID)
		}
		if cfg.Strategy == ipv6Key {
			plan.hasKeys = true
		}
	}
	if len(groups)+len(p.state.Batches)+len(p.state.Retired) == 0 {
		p.mu.Lock()
		p.limits = limits
		p.synced = now
		p.mu.Unlock()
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
	maps.Copy(snap.assigned, busy)
	maps.Copy(snap.assigned, fixed)
	if err = p.cleanup(ctx, snap, fixed, busy); err != nil {
		return err
	}
	next := ipv6State{Retired: slices.Clone(p.state.Retired)}
	for _, old := range p.state.Batches {
		for _, a := range old.Addresses {
			snap.assigned[a.IP] = true
			// Old files grouped by strategy and sometimes omitted the default device.
			plan := groups[ipv6PoolID{old.Config.CIDR, a.Device}]
			if plan == nil || !snap.owned[a] || snap.failed[a] || snap.tentative[a] || !snap.devices[a.Device] || fixed[a.IP] {
				next.Retired = append(next.Retired, a)
				continue
			}
			plan.batch.Addresses = append(plan.batch.Addresses, a)
			if old.Last.After(plan.batch.Last) {
				plan.batch.Last = old.Last
			}
		}
	}
	var added []ipv6Address
	for _, plan := range groups {
		b := &plan.batch
		prefix := netip.MustParsePrefix(b.Config.CIDR)
		capacity := limits.MaxSize
		for _, a := range next.Retired {
			if a.Device == b.Config.Interface && prefix.Contains(a.IP) && snap.owned[a] {
				capacity--
			}
		}
		p.mu.Lock()
		free := 0
		for _, a := range b.Addresses {
			if busy[a.IP] || p.refs[a.IP] != 0 {
				continue
			}
			if lease, ok := p.leases[a.IP]; !ok || !plan.keep(lease, false, now, time.Duration(limits.IdleMinutes)*time.Minute) {
				free++
			}
		}
		p.mu.Unlock()
		size := len(b.Addresses)
		count := limits.InitialSize - size
		if size > 0 && free < limits.MinFree {
			count = max(count, limits.GrowBy)
		}
		count = min(count, capacity-size)
		if count <= 0 {
			continue
		}
		addresses, e := p.prepare(ctx, b.Config, count, snap)
		added = append(added, addresses...)
		if e != nil {
			next.Retired = append(next.Retired, addresses...)
			problems = append(problems, fmt.Errorf("%s: %w", b.Config.CIDR, e))
			continue
		}
		b.Addresses = append(b.Addresses, addresses...)
		b.Last = now
	}
	if len(added) > 0 {
		// Connections can change while waiting for duplicate address detection.
		busy, err = p.inUse(ctx)
		if err != nil {
			p.state.Retired = append(p.state.Retired, added...)
			return errors.Join(err, p.save())
		}
	}
	previousLeases := p.state.Leases
	checkpoint, err := p.publish(groups, limits, next, busy, now)
	if err != nil {
		p.state.Retired = append(p.state.Retired, added...)
		return errors.Join(err, p.cleanup(ctx, snap, fixed, busy))
	}
	// Lease-only changes are checkpointed outside the request lock.
	if checkpoint {
		if err = p.save(); err != nil {
			p.state.Leases = previousLeases
			return err
		}
	}
	if len(p.state.Retired) > 0 {
		busy, err = p.inUse(ctx)
		if err != nil {
			return err
		}
		problems = append(problems, p.cleanup(ctx, snap, fixed, busy))
	}
	return errors.Join(problems...)
}

// Publish all strategies together, so a concurrent request cannot take an
// address selected for a shared account or for removal.
func (p *oauthIPv6Pool) publish(groups map[ipv6PoolID]*ipv6Plan, limits OAuthIPv6PoolSettings, next ipv6State, busy map[netip.Addr]bool, now time.Time) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	assigned := map[int64]ipv6Assignment{}
	next.Leases = map[netip.Addr]ipv6Lease{}
	idle := time.Duration(limits.IdleMinutes) * time.Minute
	for _, plan := range groups {
		b := &plan.batch
		b.owners = make(map[ipv6Owner]netip.Addr)
		free := make([]netip.Addr, 0, len(b.Addresses))
		for _, a := range b.Addresses {
			lease, ok := p.leases[a.IP]
			used := busy[a.IP] || p.refs[a.IP] > 0
			if ok && plan.keep(lease, used, now, idle) {
				b.owners[lease.Owner] = a.IP
				next.Leases[a.IP] = lease
				continue
			}
			if !used {
				free = append(free, a.IP)
			}
		}
		retire := map[netip.Addr]bool{}
		for _, id := range plan.shared {
			owner := ipv6Owner{Strategy: ipv6Shared, ID: id}
			old := b.owners[owner]
			interval := time.Duration(plan.accounts[id].IntervalMinutes) * time.Minute
			if old.IsValid() && now.Sub(next.Leases[old].Last) < interval {
				continue
			}
			if len(free) == 0 {
				continue
			}
			ip := free[0]
			free = free[1:]
			if old.IsValid() {
				delete(next.Leases, old)
				retire[old] = true
			}
			b.owners[owner] = ip
			next.Leases[ip] = ipv6Lease{Owner: owner, Since: now, Last: now}
		}
		size := len(b.Addresses) - len(retire)
		// Keep the warm reserve after the burst. A lower cap never evicts a lease.
		trim := max(0, size-limits.MaxSize)
		if now.Sub(b.Last) >= idle {
			trim = max(trim, min(size-limits.InitialSize, len(free)-limits.MinFree))
		}
		trim = min(trim, len(free))
		for _, ip := range free[:trim] {
			retire[ip] = true
		}
		b.free = len(free) - trim
		b.Addresses = slices.DeleteFunc(b.Addresses, func(a ipv6Address) bool {
			if !retire[a.IP] {
				return false
			}
			next.Retired = append(next.Retired, a)
			return true
		})
		if len(b.Addresses) == 0 {
			continue
		}
		if b.free < limits.MinFree && len(b.Addresses) < limits.MaxSize && (b.Last.Equal(now) || len(retire) > 0) {
			p.requestGrowth()
		}
		next.Batches = append(next.Batches, *b)
		for id, cfg := range plan.accounts {
			assigned[id] = ipv6Assignment{cfg, b}
		}
	}
	slices.SortFunc(next.Batches, func(a, b ipv6Batch) int {
		if a.Config.CIDR != b.Config.CIDR {
			return strings.Compare(a.Config.CIDR, b.Config.CIDR)
		}
		return strings.Compare(a.Config.Interface, b.Config.Interface)
	})
	previous := p.state
	p.state = next
	sameAddresses := sameIPv6Addresses(previous, next)
	if !sameAddresses {
		if err := p.save(); err != nil {
			p.state = previous
			return false, err
		}
	}
	p.assigned = assigned
	p.synced = now
	p.leases = maps.Clone(next.Leases)
	p.limits = limits
	return sameAddresses && !maps.Equal(previous.Leases, next.Leases), nil
}

func sameIPv6Addresses(a, b ipv6State) bool {
	if !slices.Equal(a.Retired, b.Retired) || len(a.Batches) != len(b.Batches) {
		return false
	}
	for i, x := range a.Batches {
		y := b.Batches[i]
		if x.Config != y.Config || !x.Last.Equal(y.Last) || !slices.Equal(x.Addresses, y.Addresses) {
			return false
		}
	}
	return true
}

func (p *oauthIPv6Pool) prepare(ctx context.Context, cfg ipv6PoolID, count int, snapshot ipv6Snapshot) ([]ipv6Address, error) {
	dev := cfg.Interface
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
	if prefix.Bits() >= 112 {
		available := 1 << (128 - prefix.Bits())
		for ip := range blocked {
			if prefix.Contains(ip) {
				available--
			}
		}
		if available == 0 {
			return nil, errors.New("网段内没有空闲 IPv6 地址")
		}
		count = min(count, available)
	}
	next := make([]ipv6Address, 0, count)
	// Start at a random host and visit each candidate at most once. This also
	// finds the last free addresses in a nearly full small subnet.
	b := prefix.Addr().As16()
	off := prefix.Bits() / 8
	_, _ = rand.Read(b[off:])
	b[off] = prefix.Addr().As16()[off] | (b[off] >> (prefix.Bits() % 8))
	start := netip.AddrFrom16(b)
	for ip := start; len(next) < count; {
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
	if len(next) != count {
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
