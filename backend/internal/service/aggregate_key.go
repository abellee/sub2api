package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	AggregateChat      = "chat_completions"
	AggregateResponses = "responses"
)

var (
	ErrAggregateMode     = infraerrors.BadRequest("AGGREGATE_MODE", "Edit aggregate keys with their full group configuration")
	ErrAggregateConfig   = infraerrors.BadRequest("AGGREGATE_CONFIG", "Invalid member groups, default group or switching strategy")
	ErrAggregateRoute    = infraerrors.BadRequest("AGGREGATE_ROUTE", "Choose a group and an allowlisted default model for each protocol")
	ErrAggregateNoModels = infraerrors.BadRequest("AGGREGATE_NO_MODELS", "Each member group needs an enabled model allowlist")
	ErrAggregateModel    = errors.New("model is not available in the selected groups")
)

type aggregateGroupReader interface {
	ListAggregateGroups(context.Context, []int64, bool) ([]Group, error)
	AggregateMetrics(context.Context, []int64, string) (map[int64]AggregateMetric, error)
}

// Never cache member permissions or mutable group policy inside the key snapshot.
// Preserve selection order for deterministic ties, regardless of database order.
func (s *APIKeyService) aggregateMembers(ctx context.Context, user *User, ids []int64, counts bool) ([]*Group, error) {
	var groups []Group
	var err error
	if repo, ok := s.groupRepo.(aggregateGroupReader); ok {
		groups, err = repo.ListAggregateGroups(ctx, ids, counts)
	} else {
		groups, err = s.groupRepo.ListActive(ctx)
	}
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*Group, len(groups))
	for i := range groups {
		byID[groups[i].ID] = &groups[i]
	}
	var subscriptions map[int64]bool
	members := make([]*Group, 0, len(ids))
	for _, id := range ids {
		g := byID[id]
		if g == nil {
			continue
		}
		if g.IsSubscriptionType() && subscriptions == nil {
			subs, err := s.userSubRepo.ListActiveByUserID(ctx, user.ID)
			if err != nil {
				return nil, err
			}
			subscriptions = make(map[int64]bool, len(subs))
			for _, sub := range subs {
				subscriptions[sub.GroupID] = true
			}
		}
		if s.canUserBindGroupInternal(user, g, subscriptions) {
			members = append(members, g)
		}
	}
	return members, nil
}

func aggregateProvider(route string) string {
	switch route {
	case AggregateChat, AggregateResponses:
		return GroupProtocolOpenAI
	case GroupProtocolAnthropic, GroupProtocolGoogle:
		return route
	}
	return ""
}

// This is also returned with the user-facing allowlist so the form and the
// gateway agree on aliases and on groups containing more than one vendor.
func AggregateModelProvider(g *Group, model string) string {
	if g.RequiredProtocol != "" {
		return g.RequiredProtocol
	}
	platform, ok := DetectModelPlatform(model)
	if !ok {
		switch name := strings.ToLower(strings.TrimPrefix(model, "models/")); {
		case strings.HasPrefix(name, "nano-banana"), strings.HasPrefix(name, "imagen-"), strings.HasPrefix(name, "veo-"), strings.HasPrefix(name, "gemma-"):
			platform = PlatformGemini
		case strings.HasPrefix(name, "sora-"), strings.HasPrefix(name, "qwen"):
			platform = PlatformOpenAI
		default:
			platform = g.Platform
		}
	}
	switch platform {
	case PlatformAnthropic:
		return GroupProtocolAnthropic
	case PlatformGemini:
		return GroupProtocolGoogle
	}
	if domain.UsesOpenAIGateway(platform) {
		return GroupProtocolOpenAI
	}
	return ""
}

func (s *APIKeyService) validateAggregate(ctx context.Context, user *User, defaultID *int64, cfg *AggregateKeyConfig) (*Group, error) {
	if defaultID == nil || !slices.Contains(cfg.GroupIDs, *defaultID) {
		return nil, ErrAggregateConfig
	}
	switch cfg.Strategy {
	case "available", "rate", "speed":
	default:
		return nil, ErrAggregateConfig
	}
	seen := map[int64]bool{}
	for _, id := range cfg.GroupIDs {
		if id <= 0 || seen[id] {
			return nil, ErrAggregateConfig
		}
		seen[id] = true
	}
	members, err := s.aggregateMembers(ctx, user, cfg.GroupIDs, false)
	if err != nil {
		return nil, err
	}
	if len(members) != len(cfg.GroupIDs) {
		return nil, ErrGroupNotAllowed
	}
	var primary *Group
	required := make(map[string]bool)
	for _, g := range members {
		if g.ID == *defaultID {
			primary = g
		}
		if !g.ModelAllowlistEnabled() || len(g.ModelAllowlist.Models) == 0 {
			return nil, ErrAggregateNoModels
		}
		if len(cfg.Protocols) == 0 {
			continue
		}
		for _, model := range g.ModelAllowlist.Models {
			if strings.Contains(model, "*") {
				continue
			}
			switch provider := AggregateModelProvider(g, model); provider {
			case GroupProtocolOpenAI:
				required[AggregateChat], required[AggregateResponses] = true, true
			case GroupProtocolGoogle, GroupProtocolAnthropic:
				required[provider] = true
			}
		}
	}
	if len(required) != len(cfg.Protocols) {
		return nil, ErrAggregateRoute
	}
	for route, binding := range cfg.Protocols {
		g := findAggregateGroup(members, binding.GroupID)
		if !required[route] || !validAggregateDefault(g, route, binding.DefaultModel) {
			return nil, ErrAggregateRoute
		}
	}
	return primary, nil
}

func validAggregateDefault(g *Group, route, model string) bool {
	return g != nil && !strings.Contains(model, "*") && slices.Contains(g.ModelAllowlist.Models, model) &&
		AggregateModelProvider(g, model) == aggregateProvider(route)
}

func findAggregateGroup(groups []*Group, id int64) *Group {
	for _, g := range groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

// AggregateResponseModel keeps the group fixed for the life of a WebSocket.
// The client can still choose a different allowlisted model on each turn.
func (k *APIKey) AggregateResponseModel(model string) string {
	if k == nil || k.Aggregate == nil || k.Group == nil || k.Group.ModelAllowlist.Allows(model) {
		return model
	}
	route, ok := k.Aggregate.Protocols[AggregateResponses]
	if ok && validAggregateDefault(k.Group, AggregateResponses, route.DefaultModel) {
		return route.DefaultModel
	}
	return model
}

// ResolveAggregate returns a request-local key. All downstream authorization,
// account selection, usage and billing see the selected group's ID and policy.
func (s *APIKeyService) ResolveAggregate(ctx context.Context, key *APIKey, protocol, route, model string, listing bool) (*APIKey, string, error) {
	return s.ResolveAggregateRequest(ctx, key, protocol, route, model, listing, "", nil)
}

func (s *APIKeyService) ResolveAggregateRequest(ctx context.Context, key *APIKey, protocol, route, model string, listing bool, contentType string, body []byte) (*APIKey, string, error) {
	cfg := key.Aggregate
	binding, pinned := cfg.Protocols[route]
	media := route == AggregateImages || route == AggregateVideos || route == AggregateSeedance || route == AggregateMediaRelay
	if route != "" && !media && len(cfg.Protocols) > 0 && !pinned {
		return nil, "", ErrAggregateModel
	}
	ids := cfg.GroupIDs
	if pinned {
		ids = []int64{binding.GroupID}
	}
	members, err := s.aggregateMembers(ctx, key.User, ids, s.aggregateAccounts == nil && !listing && !pinned && model != "" && len(ids) > 1)
	if err != nil {
		return nil, "", err
	}
	candidates := make([]*Group, 0, len(members))
	var mediaRoutes map[int64]string
	var spec *MediaGenerationSpec
	if !listing && len(members) > 1 && model != "" {
		spec = aggregateMediaRequest(route, model, contentType, body)
	}
	if media || spec != nil {
		mediaRoutes = make(map[int64]string, len(members))
	}
	var replacement string
	for _, g := range members {
		if !g.ModelAllowlistEnabled() {
			continue
		}
		if !listing && protocol != "" && g.RequiredProtocol != "" && g.RequiredProtocol != protocol {
			continue
		}
		if model != "" && !g.ModelAllowlist.Allows(model) {
			if !pinned || !validAggregateDefault(g, route, binding.DefaultModel) {
				continue
			}
			replacement = binding.DefaultModel
		}
		if mediaRoutes != nil {
			var relay AggregateMediaBinding
			if s.aggregateMediaBinding != nil && route != AggregateSeedance {
				relay = s.aggregateMediaBinding(g.ID)
			}
			target, ok := aggregateMediaRoute(g, route, relay)
			if !ok {
				continue
			}
			if route == AggregateMediaRelay && spec != nil && !spec.Video && strings.EqualFold(relay.EstimateKind, "video") {
				spec = aggregateMediaRequest(AggregateVideos, model, contentType, body)
			}
			mediaRoutes[g.ID] = target
		}
		candidates = append(candidates, g)
	}
	if len(candidates) == 0 {
		return nil, "", ErrAggregateModel
	}
	chosen := candidates[0]
	if key.GroupID != nil {
		if primary := findAggregateGroup(candidates, *key.GroupID); primary != nil {
			chosen = primary
		}
	}
	resolved := *key
	if listing {
		resolved.AggregateGroups = candidates
	} else if model != "" && len(candidates) > 1 {
		ordered := s.rankAggregateGroups(ctx, key, route, model, candidates, chosen, mediaRoutes, spec)
		chosen = ordered[0]
		if spec == nil {
			for _, g := range ordered[1:] {
				resolved.AggregateFallbackIDs = append(resolved.AggregateFallbackIDs, g.ID)
			}
		}
	}
	if !listing {
		chosen, err = s.aggregateTarget(ctx, key.UserID, chosen)
		if err != nil {
			return nil, "", err
		}
	}
	resolved.GroupID, resolved.Group = &chosen.ID, chosen
	return &resolved, replacement, nil
}

func (s *APIKeyService) aggregateTarget(ctx context.Context, userID int64, g *Group) (*Group, error) {
	if g.SyncIsolationEnabled || g.CacheMissIsolationEnabled {
		if repo, ok := s.groupRepo.(interface {
			AggregateIsolationTarget(context.Context, int64, *Group) (*Group, error)
		}); ok {
			return repo.AggregateIsolationTarget(ctx, userID, g)
		}
	}
	return g, nil
}
