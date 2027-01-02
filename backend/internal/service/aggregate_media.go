package service

import (
	"context"
	"errors"
)

const (
	AggregateImages     = CompositeRouteEndpointImages
	AggregateVideos     = "videos"
	AggregateSeedance   = "seedance"
	AggregateMediaRelay = "media_relay"
)

type AggregateMediaBinding struct {
	Enabled, Video bool
	EstimateKind   string
}

// Read the same live media bindings as the handlers, including admin edits.
func (s *APIKeyService) SetAggregateMediaBinding(binding func(groupID int64) AggregateMediaBinding) {
	s.aggregateMediaBinding = binding
}

// Exclude incompatible groups before ranking same-name models. Media relay
// bindings and native endpoints have different platform requirements.
func aggregateMediaRoute(g *Group, route string, binding AggregateMediaBinding) (string, bool) {
	relay, video := binding.Enabled, binding.Enabled && binding.Video
	switch route {
	case GroupProtocolGoogle:
		if relay {
			return AggregateMediaRelay, true
		}
		return route, g.AllowImageGeneration
	case AggregateImages:
		if g.Platform != PlatformOpenAI && g.Platform != PlatformGrok && g.Platform != PlatformComposite {
			return "", false
		}
		if relay {
			return AggregateMediaRelay, true
		}
		return route, g.AllowImageGeneration
	case AggregateVideos:
		if video {
			return AggregateMediaRelay, true
		}
		return route, g.AllowImageGeneration && (g.Platform == PlatformGrok || g.Platform == PlatformComposite)
	case AggregateSeedance:
		return route, g.AllowImageGeneration && (g.Platform == PlatformOpenAI || g.Platform == PlatformComposite)
	default:
		return route, relay
	}
}

type videoSessionReader interface {
	FindVideoSession(context.Context, []int64, string) (groupID, accountID int64, err error)
}

// Resolve before subscription, client and billing checks. A task has no model
// to rank, and its original account must never be replaced by a cheaper one.
func (s *APIKeyService) ResolveAggregateVideoTask(ctx context.Context, key *APIKey, task string) (*APIKey, error) {
	if s.aggregateVideoLookup == nil {
		return nil, errors.New("video session cache unavailable")
	}
	members, err := s.aggregateMembers(ctx, key.User, key.Aggregate.GroupIDs, false)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members))
	targets := make(map[int64]*Group, len(members))
	for _, g := range members {
		if !g.ModelAllowlistEnabled() || (g.RequiredProtocol != "" && g.RequiredProtocol != GroupProtocolOpenAI) {
			continue
		}
		target, err := s.aggregateTarget(ctx, key.UserID, g)
		if err != nil {
			return nil, err
		}
		ids = append(ids, target.ID)
		targets[target.ID] = target
	}
	if len(ids) == 0 {
		return nil, ErrStickySessionNotFound
	}
	session := GrokMediaVideoRequestSessionHash(task, key.UserID, key.ID)
	groupID, accountID, err := s.aggregateVideoLookup(ctx, ids, session)
	if err != nil {
		return nil, err
	}
	group := targets[groupID]
	if group == nil {
		return nil, ErrStickySessionNotFound
	}
	resolved := *key
	resolved.GroupID, resolved.Group = &group.ID, group
	resolved.AggregateVideoAccountID = accountID
	return &resolved, nil
}
