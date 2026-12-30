package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"
)

// The gateway sends only the routing plan. The manager needs no DB or API credentials.
type ipv6Update struct {
	At       time.Time
	Accounts []OAuthIPv6Account
	Settings OAuthIPv6PoolSettings
}

type ipv6RPC struct {
	Status   bool                   `json:",omitempty"`
	Update   *ipv6Update            `json:",omitempty"`
	Check    *OAuthIPv6PoolSettings `json:",omitempty"`
	Account  int64
	Strategy string
	Key      int64
	Session  string
}

type ipv6Reply struct {
	Status *IPv6PoolStatus `json:",omitempty"`
	IP     string
	Error  string
}

func ipv6Exchange(ctx context.Context, socket string, req ipv6RPC) (ipv6Reply, net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return ipv6Reply{}, nil, err
	}
	var reply ipv6Reply
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	if err = json.NewEncoder(c).Encode(req); err == nil {
		limit := int64(4096)
		if req.Status {
			limit = 64 << 20
		}
		err = json.NewDecoder(io.LimitReader(c, limit)).Decode(&reply)
	}
	if !stop() {
		err = ctx.Err()
	}
	if err == nil && reply.Error != "" {
		err = errors.New(reply.Error)
	}
	if err != nil || reply.IP == "" {
		_ = c.Close()
		return reply, nil, err
	}
	return reply, c, nil
}

func (p *oauthIPv6Pool) syncRemote(ctx context.Context, update ipv6Update) error {
	_, _, err := ipv6Exchange(ctx, p.socket, ipv6RPC{Update: &update})
	if err == nil {
		p.mu.Lock()
		p.limits = update.Settings
		p.mu.Unlock()
	}
	return err
}

// Keep one local socket open for the lifetime of the upstream request.
// A gateway crash also closes its sockets and releases the references.
func (p *oauthIPv6Pool) remoteAcquire(ctx context.Context, id int64, strategy string, caller ipv6Caller) (string, func()) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reply, c, err := ipv6Exchange(ctx, p.socket, ipv6RPC{Account: id, Strategy: strategy, Key: caller.keyID, Session: caller.session})
	if err != nil || c == nil {
		return "", nil
	}
	return reply.IP, func() { _ = c.Close() }
}

type ipv6Manager struct {
	pool   *oauthIPv6Pool
	prefix netip.Prefix
	device string
	mu     sync.Mutex // one writer across rolling gateways and growth requests
	latest *ipv6Update
}

func (m *ipv6Manager) check(v *OAuthIPv6PoolSettings) error {
	if err := v.validate(); err != nil {
		return err
	}
	if v.CIDR != "" && v.CIDR != m.prefix.String() || v.Interface != "" && v.Interface != m.device {
		return fmt.Errorf("IPv6 管理服务只允许网段 %s 和网卡 %s", m.prefix, m.device)
	}
	return nil
}

func (m *ipv6Manager) sync(ctx context.Context, u *ipv6Update) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u != nil {
		if err := m.check(&u.Settings); err != nil {
			return err
		}
		if u.Settings.CIDR == "" {
			for _, a := range u.Accounts {
				if len(a.Pool) > 0 {
					return errors.New("请先配置公共 IPv6 网段")
				}
			}
		}
		if m.latest != nil && !u.At.After(m.latest.At) {
			return nil
		}
		// An empty interface selects the administrator-approved device.
		u.Settings.Interface = m.device
		m.latest = u
	}
	plan := m.latest
	if plan == nil || time.Since(plan.At) > time.Minute {
		return errors.New("IPv6 配置同步超时")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	return m.pool.applyPlan(ctx, time.Now().UTC(), plan.Accounts, plan.Settings)
}

func (m *ipv6Manager) handle(ctx context.Context, c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req ipv6RPC
	if err := json.NewDecoder(io.LimitReader(c, 8<<20)).Decode(&req); err != nil {
		return
	}
	var reply ipv6Reply
	var err error
	switch {
	case req.Status:
		task, cancel := context.WithTimeout(ctx, 5*time.Second)
		reply.Status, err = m.pool.status(task)
		cancel()
	case req.Check != nil:
		err = m.check(req.Check)
	case req.Update != nil:
		err = m.sync(ctx, req.Update)
	default:
		var release func()
		task, cancel := context.WithTimeout(ctx, 5*time.Second)
		reply.IP, release = m.pool.acquireFor(task, req.Account, oauthIPv6Config{Strategy: req.Strategy}, ipv6Caller{keyID: req.Key, session: req.Session})
		cancel()
		if release != nil {
			defer release()
		}
	}
	if err != nil {
		reply.Error = err.Error()
	}
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if json.NewEncoder(c).Encode(reply) != nil || reply.IP == "" {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	var b [1]byte
	_, _ = c.Read(b[:])
}

// ServeIPv6Manager owns the private state file. Clients cannot supply addresses
// to add/delete, override the allowed device, or replace the state file.
func ServeIPv6Manager(ctx context.Context, l net.Listener, file, cidr, device string) error {
	cfg, err := normalizeIPv6Network(oauthIPv6Config{CIDR: cidr, Interface: device})
	if err != nil || cfg.Interface == "" {
		return errors.New("invalid IPv6 manager subnet or device")
	}
	p := newIPv6Pool(file)
	if err = p.load(); err != nil {
		return err
	}
	m := &ipv6Manager{pool: p, prefix: netip.MustParsePrefix(cfg.CIDR), device: cfg.Interface}
	// Refuse to operate on old state from a different deployment.
	verify := func(addrs []ipv6Address) error {
		for _, a := range addrs {
			if a.Device != m.device || !m.prefix.Contains(a.IP) || a.IP == m.prefix.Addr() {
				return errors.New("IPv6 state outside allowed network")
			}
		}
		return nil
	}
	for _, b := range p.state.Batches {
		if err = verify(b.Addresses); err != nil {
			return err
		}
	}
	if err = verify(p.state.Retired); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				_ = l.Close()
				return
			case <-p.wake:
				if err := m.sync(ctx, nil); err != nil {
					slog.Warn("IPv6 pool growth", "error", err)
				}
			}
		}
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go m.handle(ctx, c)
	}
}
