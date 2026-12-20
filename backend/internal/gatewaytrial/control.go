// Package gatewaytrial controls a single local standby gateway. No API keys or
// request bodies are stored here. A selection is valid only for a live lease.
package gatewaytrial

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	policyKey    = "{gateway-trial}:policy:v1"
	heartbeatKey = "{gateway-trial}:ready:v1"
	Builtin      = "builtin"
	Users        = "users"
	Canary       = "canary"
	Standalone   = "standalone"
)

var ErrNotReady = errors.New("gateway unavailable or mode outside trial scope")
var ErrPolicy = errors.New("invalid gateway policy")

type Policy struct {
	Mode    string  `json:"mode"`
	Users   []int64 `json:"users,omitempty"`
	Percent int     `json:"percent,omitempty"`
}
type selection struct {
	Policy
	Epoch string `json:"epoch"`
}
type Status struct {
	Policy
	Ready      bool   `json:"ready"`
	Restricted bool   `json:"restricted"`
	Active     int64  `json:"active"`
	Total      int64  `json:"total"`
	Reason     string `json:"reason,omitempty"`
}
type heartbeat struct {
	Epoch         string
	Restricted    bool
	Active, Total int64
	Reason        string
}

func (p Policy) valid() bool {
	switch p.Mode {
	case Builtin, Standalone:
		return p.Percent == 0 && len(p.Users) == 0
	case Users:
		if len(p.Users) == 0 || len(p.Users) > 100 || p.Percent != 0 {
			return false
		}
		for _, id := range p.Users {
			if id <= 0 {
				return false
			}
		}
		return true
	case Canary:
		return p.Percent > 0 && p.Percent < 100 && len(p.Users) == 0
	}
	return false
}
func (p Policy) permits(restricted bool) bool {
	return p.valid() && (!restricted || p.Mode == Builtin || p.Mode == Users && len(p.Users) == 1 && p.Users[0] == 2)
}
func (p Policy) Select(id int64) bool {
	if id <= 0 {
		return false
	}
	switch p.Mode {
	case Users:
		for _, u := range p.Users {
			if u == id {
				return true
			}
		}
	case Canary:
		h := fnv.New32a()
		_, _ = h.Write([]byte(strconv.FormatInt(id, 10)))
		return int(h.Sum32()%100) < p.Percent
	case Standalone:
		return true
	}
	return false
}
func read(ctx context.Context, r *redis.Client) (selection, heartbeat, error) {
	var s selection
	var h heartbeat
	v, err := r.MGet(ctx, policyKey, heartbeatKey).Result()
	if err != nil {
		return s, h, err
	}
	if raw, ok := v[0].(string); ok {
		if err = json.Unmarshal([]byte(raw), &s); err != nil {
			return selection{}, heartbeat{}, err
		}
	}
	if raw, ok := v[1].(string); ok {
		err = json.Unmarshal([]byte(raw), &h)
	}
	return s, h, err
}
func status(s selection, h heartbeat) Status {
	st := Status{Policy: Policy{Mode: Builtin}, Ready: h.Epoch != "", Restricted: h.Epoch == "" || h.Restricted, Active: h.Active, Total: h.Total}
	if s.Epoch != "" {
		if st.Ready && s.Epoch == h.Epoch && s.permits(h.Restricted) {
			st.Policy = s.Policy
		} else {
			st.Reason = h.Reason
			if st.Reason == "" {
				st.Reason = "expired"
			}
		}
	}
	return st
}
func Current(ctx context.Context, r *redis.Client) (Status, error) {
	s, h, e := read(ctx, r)
	return status(s, h), e
}
func Switch(ctx context.Context, r *redis.Client, p Policy) error {
	if !p.valid() {
		return ErrPolicy
	}
	// Emergency rollback has no dependency on the candidate, its heartbeat or the current policy.
	if p.Mode == Builtin {
		return r.Del(ctx, policyKey).Err()
	}
	_, h, err := read(ctx, r)
	if err != nil {
		return err
	}
	if h.Epoch == "" || !p.permits(h.Restricted) {
		return ErrNotReady
	}
	raw, _ := json.Marshal(selection{Policy: p, Epoch: h.Epoch})
	return r.Set(ctx, policyKey, raw, 0).Err()
}

const heartbeatTTL = 6 * time.Second
