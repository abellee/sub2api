package service

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const AggregateMinSamples = 5

type AggregateMetric struct {
	Success, Errors int64
	Latency         float64
}

type aggregateAccountLookup func(context.Context, *Group, string, string) ([]Account, error)

// Share the scheduler's eligibility checks. This pass does not reserve slots,
// set sticky sessions or send requests to any upstream.
func (s *APIKeyService) SetAggregateGateways(gateway *GatewayService, openai *OpenAIGatewayService) {
	if openai != nil {
		s.aggregateMediaGateway = openai
		s.aggregateMediaHistory, _ = openai.cache.(AggregateMediaHistory)
		if reader, ok := openai.cache.(videoSessionReader); ok {
			s.aggregateVideoLookup = func(ctx context.Context, groups []int64, session string) (int64, int64, error) {
				return reader.FindVideoSession(ctx, groups, openai.openAISessionCacheKey(session))
			}
		}
	}
	s.aggregateAccounts = func(ctx context.Context, g *Group, route, model string) ([]Account, error) {
		ctx = gateway.withGroupContext(ctx, g)
		platform := g.Platform
		switch route {
		case AggregateMediaRelay:
			if platform == PlatformGemini {
				return gateway.eligibleFailoverAccounts(ctx, &g.ID, platform, model, false)
			}
			if platform == PlatformGrok {
				return openai.eligibleFailoverAccounts(WithOpenAIProfitControlSuppressed(ctx), &g.ID, platform, model, OpenAIEndpointCapabilityGrokMediaGeneration)
			}
			return openai.eligibleFailoverAccounts(ctx, &g.ID, PlatformOpenAI, model, "")
		case AggregateVideos:
			platform = PlatformGrok
		case AggregateSeedance:
			platform = PlatformOpenAI
		}
		force, _ := ctx.Value(ctxkey.ForcePlatform).(string)
		if force != "" {
			platform = force
		} else if platform == PlatformComposite {
			endpoint := route
			switch route {
			case GroupProtocolAnthropic:
				endpoint = CompositeRouteEndpointMessages
			case GroupProtocolGoogle:
				endpoint = CompositeRouteEndpointGemini
			case "":
				endpoint = CompositeRouteEndpointAny
			}
			decision, ok, err := gateway.resolveCompositeRouteDecision(ctx, g, model, endpoint)
			if err != nil || !ok {
				return nil, err
			}
			ctx = WithCompositeRouteDecision(ctx, decision)
			platform = decision.TargetPlatform
			if isCompositePoolDecision(decision) {
				for _, p := range decision.CandidatePlatforms {
					platform = p
					if !domain.UsesOpenAIGateway(p) {
						break
					}
				}
			} else {
				model = decision.UpstreamModel
			}
		}
		if !GenericCompositePoolActive(ctx) {
			mapping, _ := gateway.ResolveChannelMappingAndRestrict(ctx, &g.ID, model)
			model = mapping.MappedModel
		}
		if openai != nil && domain.UsesOpenAIGateway(platform) {
			capability := OpenAIEndpointCapability("")
			switch route {
			case AggregateSeedance:
				ctx = WithOpenAIProfitControlSuppressed(ctx)
				capability = OpenAIEndpointCapabilitySeedance
			case AggregateVideos:
				ctx = WithOpenAIProfitControlSuppressed(ctx)
				capability = OpenAIEndpointCapabilityGrokMediaGeneration
			case AggregateImages:
				if platform == PlatformGrok {
					ctx = WithOpenAIProfitControlSuppressed(ctx)
					capability = OpenAIEndpointCapabilityGrokMediaGeneration
				} else {
					ctx = WithOpenAIImagesEndpoint(ctx)
				}
			case AggregateChat, AggregateResponses, GroupProtocolGoogle, GroupProtocolAnthropic:
				capability = OpenAIEndpointCapabilityChatCompletions
			}
			return openai.eligibleFailoverAccounts(ctx, &g.ID, NormalizeOpenAICompatiblePlatform(platform), model, capability)
		}
		return gateway.eligibleFailoverAccounts(ctx, &g.ID, platform, model, force != "")
	}
}

type aggregateCandidate struct {
	group         *Group
	route         string
	accounts      []AccountWithConcurrency
	rate, latency float64
	success, load float64
	ready         int
}

func (s *APIKeyService) rankAggregateGroups(ctx context.Context, key *APIKey, route, model string, groups []*Group, preferred *Group, mediaRoutes map[int64]string, spec *MediaGenerationSpec) []*Group {
	strategy := key.Aggregate.Strategy
	candidates := make([]aggregateCandidate, 0, len(groups))
	ids := make([]int64, 0, len(groups))
	ctx = context.WithValue(ctx, ctxkey.UserID, key.UserID)
	for _, g := range groups {
		c := aggregateCandidate{group: g, route: route}
		if mediaRoutes != nil {
			c.route = mediaRoutes[g.ID]
		}
		if s.aggregateAccounts != nil {
			accounts, err := s.aggregateAccounts(ctx, g, c.route, model)
			if err == nil && len(accounts) == 0 {
				continue
			}
			for i := range accounts {
				c.accounts = append(c.accounts, AccountWithConcurrency{ID: accounts[i].ID, MaxConcurrency: accounts[i].Concurrency})
			}
		} else if g.ActiveAccountCount == 0 {
			continue
		}
		candidates = append(candidates, c)
		ids = append(ids, g.ID)
	}
	// Leave the normal scheduler in charge of the final no-capacity explanation.
	if len(candidates) == 0 {
		return []*Group{preferred}
	}
	if len(candidates) == 1 {
		return []*Group{candidates[0].group}
	}

	var metrics map[int64]AggregateMetric
	if spec != nil {
		strategy, metrics = s.rankMedia(ctx, key, model, *spec, candidates, ids)
	} else if strategy == "rate" {
		now := time.Now()
		for i, c := range candidates {
			g := c.group
			candidates[i].rate = s.aggregateRates.Resolve(ctx, key.UserID, g.PolicyGroupID(), g.RateMultiplier) * g.PeakMultiplierAt(now)
		}
	} else if repo, ok := s.groupRepo.(aggregateGroupReader); ok {
		metrics, _ = repo.AggregateMetrics(ctx, ids, model)
	}
	switch strategy {
	case "available":
		s.aggregateAvailability(ctx, candidates, metrics)
	case "speed":
		for i, c := range candidates {
			candidates[i].latency = metrics[c.group.ID].Latency
		}
	}
	slices.SortStableFunc(candidates, func(a, b aggregateCandidate) int {
		switch strategy {
		case "rate":
			if d := cmp.Compare(a.rate, b.rate); d != 0 {
				return d
			}
		case "speed":
			if d := cmp.Compare(aggregateFlag(a.latency <= 0), aggregateFlag(b.latency <= 0)); d != 0 {
				return d
			}
			if d := cmp.Compare(a.latency, b.latency); d != 0 {
				return d
			}
		case "available":
			if d := cmp.Compare(aggregateFlag(b.ready > 0), aggregateFlag(a.ready > 0)); d != 0 {
				return d
			}
			if d := cmp.Compare(b.success, a.success); d != 0 {
				return d
			}
			if d := cmp.Compare(a.load, b.load); d != 0 {
				return d
			}
			if d := cmp.Compare(b.ready, a.ready); d != 0 {
				return d
			}
		}
		return cmp.Compare(aggregateFlag(b.group == preferred), aggregateFlag(a.group == preferred))
	})
	ordered := make([]*Group, len(candidates))
	for i, c := range candidates {
		ordered[i] = c.group
	}
	return ordered
}

func (s *APIKeyService) aggregateAvailability(ctx context.Context, candidates []aggregateCandidate, metrics map[int64]AggregateMetric) {
	var batch []AccountWithConcurrency
	seen := map[int64]bool{}
	var successes, total int64
	for _, c := range candidates {
		m := metrics[c.group.ID]
		if n := m.Success + m.Errors; n >= AggregateMinSamples {
			successes += m.Success
			total += n
		}
		for _, a := range c.accounts {
			if !seen[a.ID] {
				seen[a.ID] = true
				batch = append(batch, a)
			}
		}
	}
	var loads map[int64]*AccountLoadInfo
	if s.concurrencyService != nil && len(batch) > 0 {
		loads, _ = s.concurrencyService.GetAccountsLoadBatchFresh(ctx, batch)
	}
	for i := range candidates {
		c := &candidates[i]
		m := metrics[c.group.ID]
		if n := m.Success + m.Errors; n >= AggregateMinSamples {
			c.success = float64(m.Success) / float64(n)
		} else if total > 0 {
			// A new group starts at the observed average, not 0% or 100%.
			c.success = float64(successes) / float64(total)
		}
		var capacity, used int
		for _, a := range c.accounts {
			busy := 0
			if l := loads[a.ID]; l != nil {
				busy = l.CurrentConcurrency + l.WaitingCount
			}
			if a.MaxConcurrency <= 0 || busy < a.MaxConcurrency {
				c.ready++
			}
			if a.MaxConcurrency > 0 {
				capacity += a.MaxConcurrency
				used += busy
			}
		}
		if capacity > 0 {
			c.load = float64(used) / float64(capacity)
		}
	}
}

func aggregateFlag(flag bool) int {
	if flag {
		return 1
	}
	return 0
}
