package service

import (
	"context"
	"net/netip"
	"time"
)

// Session is the gateway's key-isolated hash. Never send the original header or credential.
type ipv6Client struct {
	Account int64  `json:"account"`
	Key     int64  `json:"key"`
	Session string `json:"session"`
}
type ipv6Activity struct {
	ipv6Client
	Since    int64 `json:"since"`
	Requests int   `json:"requests"`
}

// Called under the same lock as refs. Shared and key leases can serve many sessions.
func (p *oauthIPv6Pool) recordClient(ip netip.Addr, client ipv6Client) {
	if p.active == nil {
		p.active = make(map[netip.Addr]map[ipv6Client]ipv6Activity)
	}
	clients := p.active[ip]
	if clients == nil {
		clients = make(map[ipv6Client]ipv6Activity)
		p.active[ip] = clients
	}
	a := clients[client]
	if a.Requests == 0 {
		a = ipv6Activity{ipv6Client: client, Since: time.Now().Unix()}
	}
	a.Requests++
	clients[client] = a
}

func (p *oauthIPv6Pool) releaseClient(ip netip.Addr, client ipv6Client) {
	clients := p.active[ip]
	a := clients[client]
	a.Requests--
	if a.Requests > 0 {
		clients[client] = a
		return
	}
	delete(clients, client)
	if len(clients) == 0 {
		delete(p.active, ip)
	}
}

type IPv6PoolStatus struct {
	At        int64                 `json:"at"`
	Synced    int64                 `json:"synced"`
	Limits    OAuthIPv6PoolSettings `json:"limits"`
	Addresses []ipv6AddressStatus   `json:"addresses"`
}

type ipv6AddressStatus struct {
	ipv6PoolID
	ipv6Client
	IP       netip.Addr     `json:"ip"`
	Strategy string         `json:"strategy"`
	Since    int64          `json:"since"`
	Last     int64          `json:"last"`
	Due      int64          `json:"due"`
	Requests int            `json:"requests"`
	Busy     bool           `json:"busy"`
	Retiring bool           `json:"retiring"`
	Clients  []ipv6Activity `json:"clients,omitempty"`
}

func (s *OpenAIGatewayService) IPv6PoolStatus(ctx context.Context) (*IPv6PoolStatus, error) {
	if s == nil || s.oauthIPv6 == nil {
		return nil, ErrOAuthIPv6Unavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	p := s.oauthIPv6
	if p.socket == "" {
		return p.status(ctx)
	}
	reply, _, err := ipv6Exchange(ctx, p.socket, ipv6RPC{Status: true})
	if err != nil {
		return nil, err
	}
	if reply.Status == nil {
		return nil, ErrOAuthIPv6Unavailable
	}
	return reply.Status, nil
}

func (p *oauthIPv6Pool) status(ctx context.Context) (*IPv6PoolStatus, error) {
	busy, err := p.net.busy(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.synced.IsZero() {
		return nil, ErrOAuthIPv6Unavailable
	}
	out := &IPv6PoolStatus{At: time.Now().Unix(), Synced: p.synced.Unix(), Limits: p.limits, Addresses: []ipv6AddressStatus{}}
	appendIP := func(ip netip.Addr, pool ipv6PoolID, retiring bool) {
		row := ipv6AddressStatus{ipv6PoolID: pool, IP: ip, Busy: busy[ip], Requests: p.refs[ip], Retiring: retiring}
		for _, a := range p.active[ip] {
			row.Clients = append(row.Clients, a)
		}
		if l, ok := p.leases[ip]; ok {
			row.Strategy = l.Owner.Strategy
			row.Key = l.KeyID
			if row.Strategy == ipv6Key {
				row.Key = l.Owner.ID
			} else {
				row.Account = l.Owner.ID
			}
			row.Session = l.Owner.Session
			if !l.Since.IsZero() {
				row.Since = l.Since.Unix()
			}
			if row.Strategy == ipv6Shared {
				row.Since = l.Last.Unix()
				row.Due = row.Since + int64(p.assigned[row.Account].config.IntervalMinutes)*60
			} else {
				row.Last = l.Last.Unix()
				if row.Requests == 0 {
					row.Due = row.Last + int64(p.limits.IdleMinutes)*60
				}
			}
		}
		out.Addresses = append(out.Addresses, row)
	}
	seen := make(map[*ipv6Batch]bool)
	for _, assignment := range p.assigned {
		b := assignment.batch
		if seen[b] {
			continue
		}
		seen[b] = true
		for _, a := range b.Addresses {
			appendIP(a.IP, b.Config, false)
		}
	}
	for _, a := range p.retiring {
		appendIP(a.IP, ipv6PoolID{Interface: a.Device}, true)
	}
	return out, nil
}
