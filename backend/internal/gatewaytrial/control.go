// Package gatewaytrial controls a single local standby gateway. No API keys or
// request bodies are stored here. Only an explicit switch changes the selected policy.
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
	ownerKey     = "{gateway-trial}:owner:v1"
	warningKey   = "{gateway-trial}:warning:v1"
	failuresKey  = "{gateway-trial}:failures:v1"
	Builtin      = "builtin"
	Users        = "users"
	Canary       = "canary"
	Wave         = "wave"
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
	StartedAt    int64  `json:"started_at,omitempty"`
	Epoch        string `json:"epoch"`
	Reason       string `json:"reason,omitempty"`
	RolledBackAt int64  `json:"rolled_back_at,omitempty"`
}
type Alert struct {
	Warning  string `json:"warning,omitempty"`
	WarnedAt int64  `json:"warned_at,omitempty"`
}
type Build struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
}

type Status struct {
	Build *Build `json:"standalone_build,omitempty"`
	Alert
	Signal string `json:"signal,omitempty"`
	Policy
	Wave         *WaveStatus `json:"wave,omitempty"`
	Ready        bool        `json:"ready"`
	Restricted   bool        `json:"restricted"`
	Active       int64       `json:"active"`
	Total        int64       `json:"total"`
	LastMinute   *int64      `json:"last_minute,omitempty"`
	Reason       string      `json:"reason,omitempty"`
	RolledBackAt int64       `json:"rolled_back_at,omitempty"`
	Failures     []Failure   `json:"failures,omitempty"`
}

// Failure contains the error returned by the gateway or billing, never a request body.
type Failure struct {
	RequestID       string `json:"request_id"`
	ClientRequestID string `json:"client_request_id,omitempty"`
	Status          int    `json:"status,omitempty"`
	Code            string `json:"code,omitempty"`
	Raw             string `json:"raw_error"`
	Response        string `json:"response_body,omitempty"`
	Truncated       bool   `json:"truncated,omitempty"`
	At              int64  `json:"at"`
}
type heartbeat struct {
	Build         *Build `json:",omitempty"`
	Epoch         string
	SupportsWave  bool
	Restricted    bool
	Active, Total int64
	LastMinute    *int64
}

func (p Policy) valid() bool {
	switch p.Mode {
	case Builtin, Standalone, Wave:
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
func (p Policy) permits(h heartbeat) bool {
	if p.Mode == Wave && !h.SupportsWave {
		return false
	}
	return !h.Restricted || p.Mode == Builtin || p.Mode == Users && len(p.Users) == 1 && p.Users[0] == 2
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
	return decode(r.MGet(ctx, policyKey, heartbeatKey).Result())
}
func decode(v []any, err error) (selection, heartbeat, error) {
	var s selection
	var h heartbeat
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

const waveMinutes = 5

var waveSteps = []int{5, 10, 25, 50, 100}

type WaveStatus struct {
	Steps   []int `json:"steps"`
	Minutes int   `json:"minutes"`
	Step    int   `json:"step,omitempty"`
	NextAt  int64 `json:"next_at,omitempty"`
}

// Both processes derive the step from the same start time. No timer can
// reactivate a wave after rollback or a change of policy.
func (s selection) waveAt(now int64) WaveStatus {
	const interval = waveMinutes * 60 * 1000
	step := 1 + min(int(max(now-s.StartedAt, 0)/interval), len(waveSteps)-1)
	w := WaveStatus{Steps: waveSteps, Minutes: waveMinutes, Step: step}
	if step < len(waveSteps) {
		w.NextAt = s.StartedAt + int64(step)*interval
	}
	return w
}

func status(s selection, h heartbeat) Status {
	st := Status{Build: h.Build, Policy: Policy{Mode: Builtin}, Ready: h.Epoch != "", Restricted: h.Epoch == "" || h.Restricted, Active: h.Active, Total: h.Total, LastMinute: h.LastMinute}
	if h.SupportsWave && !st.Restricted {
		st.Wave = &WaveStatus{Steps: waveSteps, Minutes: waveMinutes}
	}
	if s.Mode == "" || s.Mode == Builtin {
		st.Reason, st.RolledBackAt = s.Reason, s.RolledBackAt
		return st
	}
	st.Policy = s.Policy
	if h.Epoch != "" && !s.permits(h) {
		st.Signal = "scope_changed"
	} else if h.Epoch != s.Epoch {
		st.Signal = "expired"
	}
	if s.Mode == Wave {
		w := s.waveAt(time.Now().UnixMilli())
		st.Wave, st.Percent = &w, w.Steps[w.Step-1]
	}
	return st
}

func Current(ctx context.Context, r *redis.Client) (Status, error) {
	// Only the status endpoint needs the error bodies. Routing reads remain small.
	v, err := r.MGet(ctx, policyKey, heartbeatKey, failuresKey, warningKey).Result()
	s, h, err := decode(v, err)
	if err != nil {
		return Status{}, err
	}
	st := status(s, h)
	if raw, ok := v[3].(string); ok {
		if err := json.Unmarshal([]byte(raw), &st.Alert); err != nil {
			return Status{}, err
		}
	}
	if raw, ok := v[2].(string); ok && (st.Warning != "" || st.Reason != "") {
		err = json.Unmarshal([]byte(raw), &st.Failures)
	}
	return st, err
}
func Switch(ctx context.Context, r *redis.Client, p Policy) error {
	if !p.valid() {
		return ErrPolicy
	}
	// Emergency rollback has no dependency on the candidate, its heartbeat or the current policy.
	s := selection{Policy: p}
	if p.Mode == Builtin {
		s.Reason, s.RolledBackAt = "manual", time.Now().UnixMilli()
	} else {
		_, h, err := read(ctx, r)
		if err != nil {
			return err
		}
		if h.Epoch == "" || !p.permits(h) {
			return ErrNotReady
		}
		s.Epoch = h.Epoch
		s.StartedAt = time.Now().UnixMilli()
	}
	raw, _ := json.Marshal(s)
	applied, err := switchPolicy.Run(ctx, r, []string{policyKey, failuresKey, heartbeatKey, warningKey}, s.Epoch, raw).Int()
	if err == nil && applied == 0 {
		return ErrNotReady
	}
	return err
}

// Keep the diagnosis on manual rollback. Only a new trial clears it.
var switchPolicy = redis.NewScript(`
if ARGV[1] == '' then
    local old = redis.call('GET', KEYS[1])
    if old then
        local ok, s = pcall(cjson.decode, old)
        if ok and type(s) == 'table' then
            if s.mode == 'builtin' then return 1 end
            if s.epoch and not redis.call('GET', KEYS[4]) then
                local live, h = pcall(cjson.decode, redis.call('GET', KEYS[3]) or '{}')
                if not live or type(h) ~= 'table' or h.Epoch ~= s.epoch then
                    redis.call('SET', KEYS[4], '{"warning":"expired"}')
                end
            end
        end
    end
else
    local h = redis.call('GET', KEYS[3])
    if not h or cjson.decode(h).Epoch ~= ARGV[1] then return 0 end
    if cjson.decode(ARGV[2]).mode == 'wave' then
        local old = redis.call('GET', KEYS[1])
        if old then
            local s = cjson.decode(old)
            if s.mode == 'wave' and (s.started_at or 0) > 0 then return 1 end
        end
    end
    redis.call('DEL', KEYS[2], KEYS[4])
end
redis.call('SET', KEYS[1], ARGV[2])
return 1`)

// Diagnostics never write the routing policy or invalidate the heartbeat.
// A replacement gateway can report failures on an inherited selection.
var saveWarning = redis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local s = cjson.decode(raw)
if s.mode == 'builtin' or (s.started_at or 0) > tonumber(ARGV[2]) then return 0 end
local h = redis.call('GET', KEYS[3])
local epoch = h and cjson.decode(h).Epoch or redis.call("GET", KEYS[5]) or s.epoch
if epoch ~= ARGV[1] then return 0 end
redis.call('SET', KEYS[4], ARGV[3])
redis.call('SET', KEYS[2], ARGV[4])
return 1`)

type warning struct {
	epoch string
	Alert
	failures []Failure
}

func (b warning) save(ctx context.Context, r *redis.Client) error {
	alert, _ := json.Marshal(b.Alert)
	details, _ := json.Marshal(b.failures)
	return saveWarning.Run(ctx, r, []string{policyKey, failuresKey, heartbeatKey, warningKey, ownerKey}, b.epoch, b.WarnedAt, alert, details).Err()
}

const heartbeatTTL = 6 * time.Second
