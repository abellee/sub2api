package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

//go:embed account_error_monitor.lua
var errorMonitorLua string
var errorScript = redis.NewScript(errorMonitorLua)

const policyKey = monitorKey + ":errors"

type errorGroup struct {
	Policy  q.ErrorPolicy
	Members map[int64]bool
}
type errorMonitor struct {
	cache  *redis.Client
	groups map[int64]errorGroup
}

func (b *QualityBridge) syncErrorPolicies(ctx context.Context, targets map[string]q.MonitorTarget) error {
	groups := map[int64]errorGroup{}
	for _, t := range targets {
		if !t.Plan.Enabled || !t.Plan.Errors.Enabled {
			continue
		}
		v := groups[t.Group]
		if v.Members == nil {
			v = errorGroup{t.Plan.Errors, map[int64]bool{}}
		}
		for _, a := range t.Members {
			v.Members[a.ID] = a.Available
		}
		groups[t.Group] = v
	}
	return b.installErrorPolicies(ctx, groups)
}

func (b *QualityBridge) installErrorPolicies(ctx context.Context, groups map[int64]errorGroup) error {
	if b.cache == nil {
		if len(groups) > 0 {
			return errors.New("报错监测需要 Redis")
		}
		return nil
	}
	raw, _ := json.Marshal(groups)
	old := b.gateway.errorMonitor.Load()
	changed := old == nil || !reflect.DeepEqual(old.groups, groups)
	// Remove leases, recovery stages and membership together. A gateway that
	// has not received the refresh yet cannot create a new lease after this.
	_, err := b.cache.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		if changed && old != nil {
			for group, prev := range old.groups {
				if prev.Policy.GroupMaxPercent > 0 && groups[group].Policy.GroupMaxPercent == 0 {
					pipe.Del(ctx, groupErrorKeys(group)...)
				}
				for id := range prev.Members {
					if _, ok := groups[group].Members[id]; ok {
						continue
					}
					keys := errorKeys(group, id)
					pipe.HDel(ctx, keys[0], strconv.FormatInt(id, 10))
					pipe.Del(ctx, keys[1:len(keys)-1]...)
					pipe.SRem(ctx, keys[len(keys)-1], id)
				}
			}
		}
		for group, v := range groups {
			ids := make([]any, 0, len(v.Members))
			for id := range v.Members {
				ids = append(ids, id)
			}
			if len(ids) > 0 {
				pipe.SAdd(ctx, routeKey(group)+":members", ids...)
			}
		}
		pipe.Set(ctx, policyKey, raw, 0)
		if changed {
			pipe.Publish(ctx, monitorKey, "refresh")
		}
		return nil
	})
	if err == nil {
		b.gateway.errorMonitor.Store(&errorMonitor{b.cache, groups})
	}
	return err
}
func (g *OpenAIGatewayService) errorGroup(group *int64) (*errorMonitor, errorGroup) {
	if g != nil && group != nil {
		if m := g.errorMonitor.Load(); m != nil {
			if v, ok := m.groups[*group]; ok {
				return m, v
			}
		}
	}
	return nil, errorGroup{}
}
func routeKey(group int64) string { return fmt.Sprintf("%s:{%d}", policyKey, group) }
func errorKeys(group, id int64) []string {
	prefix := routeKey(group)
	key := prefix + ":" + strconv.FormatInt(id, 10)
	return []string{prefix, key, key + ":total", key + ":errors", key + ":active", key + ":results", key + ":history", key + ":recovering", prefix + ":members"}
}
func groupErrorKeys(group int64) []string {
	prefix := routeKey(group)
	return []string{prefix + ":total", prefix + ":errors"}
}
func (m *errorMonitor) call(ctx context.Context, group, id int64, op, token, outcome string, limit int, last string) *redis.Cmd {
	keys := append(errorKeys(group, id), groupErrorKeys(group)...)
	p, _ := json.Marshal(m.groups[group].Policy)
	return errorScript.Run(ctx, m.cache, keys, op, id, token, outcome, p, time.Now().Unix(), limit, last)
}

// Read the small set of restricted accounts once per selection. The final
// admission script handles races with a stop while waiting for a slot.
type errorRoutingKey struct{}
type errorRouting struct {
	oauthFirst       bool
	rank             map[int64]int
	last             int64
	cacheBinding     int64
	limitedTrials    map[int64]string
	preferCacheTrial bool
	trialAccounts    []int64
}

func routing(ctx context.Context) errorRouting {
	r, _ := ctx.Value(errorRoutingKey{}).(errorRouting)
	return r
}
func (g *OpenAIGatewayService) withMonitorRouting(ctx context.Context, group *int64, sessionHash string) context.Context {
	source := g.monitorSourceGroup(ctx, group)
	r := g.groupErrorRouting(ctx, group)
	if source != 0 {
		parent := g.groupErrorRouting(ctx, &source)
		if len(r.rank) == 0 {
			r = parent
		} else {
			for id, rank := range parent.rank {
				if local, ok := r.rank[id]; !ok || rank > local {
					r.rank[id] = rank
				}
			}
		}
	}
	if group != nil {
		if snapshot := g.currentMonitors(); snapshot != nil {
			// A separately monitored child owns its setting, including explicit off.
			first, local := snapshot.oauthFirst[*group]
			if !local && source != 0 {
				first = snapshot.oauthFirst[source]
			}
			r.oauthFirst = first
			trials := snapshot.trials[*group]
			if len(trials) == 0 && source != 0 {
				trials = snapshot.trials[source]
			}
			r.applyCacheTrial(snapshot.actions[*group], sessionHash, trials)
		}
	}
	if !r.hasRestrictions() && !r.preferCacheTrial && !r.oauthFirst {
		return ctx
	}
	return context.WithValue(ctx, errorRoutingKey{}, r)
}

func (g *OpenAIGatewayService) groupErrorRouting(ctx context.Context, group *int64) errorRouting {
	m, v := g.errorGroup(group)
	if m == nil {
		return errorRouting{}
	}
	data, err := m.cache.HGetAll(ctx, routeKey(*group)).Result()
	if err != nil || len(data) == 0 {
		return errorRouting{}
	}
	r := errorRouting{rank: map[int64]int{}}
	now := time.Now().Unix()
	snapshot := g.currentMonitors()
	var remaining bool
	var first int64
	for id, available := range v.Members {
		if snapshot != nil && snapshot.actions[*group][id] == q.MonitorStop {
			continue
		}
		if snapshot.restored(*group, id, now) {
			remaining = remaining || available
			continue
		}
		var state [3]int64
		if raw := data[strconv.FormatInt(id, 10)]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &state)
		}
		stage, until, next := state[0], state[1], state[2]
		if stage == -1 && until > now {
			r.rank[id] = 101
			if available && (first == 0 || until < first || until == first && id < r.last) {
				first = until
				r.last = id
			}
			continue
		}
		remaining = remaining || available
		if stage == -1 && v.Policy.Gradual {
			stage = 1
		}
		if stage < 1 || !v.Policy.Gradual {
			continue
		}
		rank := 100
		if stage > 1 {
			rank -= v.Policy.Steps[stage-2].PriorityPercent
		}
		if rank < 100 && rand.IntN(100) >= rank {
			rank = 0
		}
		if available && next <= now && !g.monitorLow(group, id) {
			rank = -1
		}
		r.rank[id] = rank
	}
	if remaining || !v.Policy.KeepLast {
		r.last = 0
	} else if r.last != 0 {
		r.rank[r.last] = 100
	}
	return r
}
func (r errorRouting) hasRestrictions() bool { return len(r.rank) > 0 || r.limitedTrials != nil }

// Only the actual session/response owner can bypass cache sampling.
// A restriction in either group for any other reason still wins.
func (g *OpenAIGatewayService) withCacheBinding(ctx context.Context, group *int64, id int64) context.Context {
	if group == nil || id <= 0 {
		return ctx
	}
	s := g.currentMonitors()
	if s == nil || s.decisions == nil || (!s.decisions.CacheOnly[*group][id] && !s.decisions.CacheOnly[s.sources[*group]][id]) {
		return ctx
	}
	r := routing(ctx)
	if _, recovering := r.rank[id]; recovering {
		return ctx
	}
	now := time.Now().Unix()
	for _, gid := range [2]int64{*group, s.sources[*group]} {
		if s.decisions.Local[gid][id] != "" && !s.restored(gid, id, now) && !s.decisions.CacheOnly[gid][id] {
			return ctx
		}
	}
	r.cacheBinding = id
	return context.WithValue(ctx, errorRoutingKey{}, r)
}

func (r errorRouting) limitedTrial(id int64) bool {
	return id != r.cacheBinding && r.limitedTrials[id] == q.MonitorTrial && !slices.Contains(r.trialAccounts, id)
}
func (r errorRouting) skipSticky(id int64) bool {
	return r.rank[id] > 0 || r.limitedTrial(id)
}
func (g *OpenAIGatewayService) skipDemotedBinding(ctx context.Context, group *int64, id int64) bool {
	return routing(ctx).cacheBinding != id && g.monitorLow(group, id)
}
func (r errorRouting) stopped(id int64) bool {
	return r.rank[id] > 100 || r.limitedTrial(id)
}

const monitorPreferredOAuthTier = -1

// Keep sampled recovery traffic ahead of normal selection and never promote
// a restricted account. The same tiers apply before top-K and in legacy mode.
func (r errorRouting) accountTier(a *Account, actions map[int64]string) int {
	action := actions[a.ID]
	level := r.priority(a.ID, action)
	if r.oauthFirst && level == 0 && action == "" && a.IsOpenAIOAuth() {
		return monitorPreferredOAuthTier
	}
	return level * 2 // Leave an intermediate tier between sampled trials and normal accounts.
}

func (r errorRouting) priority(id int64, action string) int {
	if action == q.MonitorLow && id != r.cacheBinding {
		return 100
	}
	if action == q.MonitorTrial && r.preferCacheTrial && r.rank[id] == 0 {
		if slices.Contains(r.trialAccounts, id) {
			return -2
		}
		return -1
	}
	return r.rank[id]
}

// Each attempt owns a unique lease. An old attempt cannot change a new stage.
type ErrorAttempt struct {
	m                 *errorMonitor
	group, source, id int64
	token             string
}

func (g *OpenAIGatewayService) BeginErrorAttempt(ctx context.Context, group *int64, a *Account, token string) (*ErrorAttempt, bool) {
	if g == nil || group == nil {
		return nil, true
	}
	source := g.monitorSourceGroup(ctx, group)
	if g.monitorStopped(group, a.ID) {
		return nil, false
	}
	m := g.errorMonitor.Load()
	if m == nil {
		return nil, true
	}
	var attempt *ErrorAttempt
	for _, gid := range [2]int64{*group, source} {
		v := m.groups[gid]
		if _, ok := v.Members[a.ID]; !ok {
			continue
		}
		if token == "" {
			token = uuid.NewString()
		}
		op := "start"
		if gid == source {
			op = "inherit"
		}
		mode := ""
		if g.currentMonitors().restored(gid, a.ID, time.Now().Unix()) {
			mode = "temporary"
		}
		n, err := m.call(ctx, gid, a.ID, op, token, "", a.Concurrency, mode).Int()
		if n == -1 && v.Policy.KeepLast && g.groupErrorRouting(ctx, &gid).last == a.ID {
			n, err = m.call(ctx, gid, a.ID, op, token, "", a.Concurrency, "last").Int()
		}
		if err != nil {
			slog.Warn("group error monitor admission unavailable", "error", err)
			continue
		}
		if n <= 0 {
			attempt.finish("") // Release the local slot if the source refused admission.
			return nil, false
		}
		if n == 2 { // Healthy source, keep normal traffic statistics local.
			continue
		}
		if attempt == nil {
			attempt = &ErrorAttempt{m: m, id: a.ID, token: token}
		}
		if gid == source {
			attempt.source = gid
		} else {
			attempt.group = gid
		}
	}
	return attempt, true
}
func (a *ErrorAttempt) Managed(account *Account) *Account {
	if a == nil {
		return account
	}
	private := *account
	private.groupErrorManaged = true
	return &private
}
func (a *ErrorAttempt) Token() string {
	if a == nil {
		return ""
	}
	// Settlement may run on another gateway before it knows the new isolation group.
	if a.source != 0 {
		return a.token + "." + strconv.FormatInt(a.source, 10)
	}
	return a.token
}
func (a *ErrorAttempt) finish(outcome string) {
	if a == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, gid := range [2]int64{a.group, a.source} {
		if gid == 0 {
			continue
		}
		if err := a.m.call(ctx, gid, a.id, "finish", a.token, outcome, 0, "").Err(); err != nil {
			slog.Warn("group error result unavailable", "error", err)
		}
	}
}
func (a *ErrorAttempt) Finish(ctx context.Context, result *OpenAIForwardResult, err error) {
	if a == nil {
		return
	}
	outcome := ""
	if ctx.Err() == nil && (result == nil || !result.ClientDisconnect) {
		if err != nil {
			outcome = errorOutcome(err)
		} else if result != nil && result.SucceededForScheduling() {
			outcome = "ok"
		}
	}
	a.finish(outcome)
}
func errorStatus(code int) string {
	if code == 429 || code >= 500 && code <= 599 {
		return fmt.Sprintf("上游 HTTP %d", code)
	}
	return ""
}
func errorOutcome(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrInsufficientBalance) {
		return ""
	}
	var upstream *UpstreamFailoverError
	var image *OpenAIImagesUpstreamError
	var stream *upstreamStreamError
	var network net.Error
	switch {
	case errors.As(err, &upstream):
		if upstream.IsCredentialFailure() || upstream.Stage == GatewayFailureStageRequestCompatibility || upstream.Scope == GatewayFailureScopeRequest || upstream.RequestScopedTransient {
			return ""
		}
		if IsOpenAISilentRefusalErrorBody(upstream.ResponseBody) {
			return "上游空响应"
		}
		return errorStatus(upstream.StatusCode)
	case errors.As(err, &image):
		return errorStatus(image.StatusCode)
	case errors.As(err, &stream), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, ErrOpenAIUpstreamStreamTruncated), strings.HasPrefix(err.Error(), "stream usage incomplete"), strings.HasPrefix(err.Error(), "image stream incomplete"):
		return "上游响应中断"
	case errors.As(err, &network):
		return "上游连接失败或超时"
	}
	return ""
}
func (g *OpenAIGatewayService) FinishMediaAttempt(group, id int64, token string, success bool, code int) {
	if g == nil || token == "" {
		return
	}
	m := g.errorMonitor.Load()
	if m == nil {
		return
	}
	raw, inherited, _ := strings.Cut(token, ".")
	source, _ := strconv.ParseInt(inherited, 10, 64)
	if _, ok := m.groups[group].Members[id]; !ok {
		group = 0
	}
	if _, ok := m.groups[source].Members[id]; !ok {
		source = 0
	}
	outcome := errorStatus(code)
	if success {
		outcome = "ok"
	}
	(&ErrorAttempt{m: m, group: group, source: source, id: id, token: raw}).finish(outcome)
}
func (b *QualityBridge) ErrorStats(ctx context.Context, group, reset int64) (map[int64]json.RawMessage, error) {
	m, v := b.gateway.errorGroup(&group)
	rows := map[int64]json.RawMessage{}
	if reset > 0 {
		if _, ok := v.Members[reset]; !ok {
			return nil, errors.New("账号不在监测组内")
		}
		if err := m.call(ctx, group, reset, "reset", "", "", 0, "").Err(); err != nil {
			return nil, err
		}
	}
	if m == nil {
		return rows, nil
	}
	r := b.gateway.groupErrorRouting(ctx, &group)
	for id := range v.Members {
		last := ""
		if id == r.last {
			last = "last"
		}
		raw, err := m.call(ctx, group, id, "read", "", "", 0, last).Text()
		if err != nil {
			return nil, err
		}
		rows[id] = json.RawMessage(raw)
	}
	return rows, nil
}
