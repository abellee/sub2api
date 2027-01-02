//go:build unit

package service

import (
	"bytes"
	"context"
	"mime/multipart"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type mediaHistoryStub map[int64][]MediaOutcome

func (m mediaHistoryStub) RecordMediaOutcome(_ context.Context, id int64, _, _ string, result MediaOutcome) error {
	m[id] = append(m[id], result)
	return nil
}
func (m mediaHistoryStub) MediaOutcomes(context.Context, []int64, string) (map[int64][]MediaOutcome, error) {
	return m, nil
}

func mediaTestSamples(spec MediaGenerationSpec, successes, failures int, ms int64) []MediaOutcome {
	rows := make([]MediaOutcome, successes+failures)
	for i := range successes {
		rows[i] = MediaOutcome{Success: true, Millis: ms, Spec: spec}
	}
	return rows
}

func TestAggregateMediaRequestSpec(t *testing.T) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("image", "input.png")
	require.NoError(t, err)
	_, err = part.Write([]byte("file"))
	require.NoError(t, err)
	require.NoError(t, w.WriteField("size", "4096x2048"))
	require.NoError(t, w.WriteField("n", "3"))
	require.NoError(t, w.Close())
	require.Equal(t, ImageGenerationSpec("4K", 3), *aggregateMediaRequest(AggregateImages, "image", w.FormDataContentType(), body.Bytes()))
	require.Equal(t, VideoGenerationSpec("720p", 7), *aggregateMediaRequest(AggregateMediaRelay, "shared", "", []byte(`{"resolution":"hd","seconds":7}`)))
	require.Equal(t, ImageGenerationSpec("4K", 2), *aggregateMediaRequest(GroupProtocolGoogle, "gemini-pro", "", []byte(`{"generationConfig":{"candidateCount":2,"imageConfig":{"imageSize":"4K"}}}`)))
	require.Nil(t, aggregateMediaRequest(GroupProtocolGoogle, "gemini-pro", "", []byte(`{"contents":[{"parts":[{"inlineData":{"mimeType":"image/png"}}]}]}`)))
	require.Nil(t, aggregateMediaRequest(AggregateChat, "gpt", "", nil))
}

func TestAggregateMediaCostAndAvailability(t *testing.T) {
	ctx := context.Background()
	groups := &aggregateTestGroups{rows: []Group{aggregateTestGroup(10, 1, "shared"), aggregateTestGroup(20, 1, "shared")}}
	for i := range groups.rows {
		g := &groups.rows[i]
		g.AllowImageGeneration = true
		g.Platform = PlatformGrok
	}
	a, b := &groups.rows[0], &groups.rows[1]
	a.ImagePrice4K = new(0.30)
	a.ImagePrice1K = new(0.05)
	a.VideoPrice720P = new(0.04)
	cfg := &config.Config{}
	svc := NewAPIKeyService(nil, nil, groups, nil, nil, nil, cfg)
	gw := &OpenAIGatewayService{billingService: NewBillingService(cfg, nil), resolver: newOpenAIImageChannelPricingResolverForTest(t, b.ID, "shared", 0.20)}
	svc.aggregateMediaGateway = gw
	key := &APIKey{ID: 7, UserID: 2, User: &User{ID: 2}, GroupID: &a.ID, Aggregate: &AggregateKeyConfig{GroupIDs: []int64{10, 20}, Strategy: "rate"}}
	check := func(route, body string, want int64) {
		t.Helper()
		resolved, _, err := svc.ResolveAggregateRequest(ctx, key, GroupProtocolOpenAI, route, "shared", false, "application/json", []byte(body))
		require.NoError(t, err)
		require.Equal(t, want, *resolved.GroupID)
		require.Empty(t, resolved.AggregateFallbackIDs)
		require.Equal(t, int64(10), *key.GroupID)
	}
	check(AggregateImages, `{"size":"4K","n":2}`, 20)
	check(AggregateImages, `{"size":"1K"}`, 10)
	k := *key
	k.Group = a
	price, token, ok := gw.mediaQuote(ctx, &k, AggregateImages, "shared", ImageGenerationSpec("4k", 3), 1)
	require.True(t, ok)
	require.False(t, token)
	require.InDelta(t, 0.90, price, 1e-9)
	a.ImagePrice2K = new(0.28)
	check(AggregateImages, `{}`, 20)
	svc.SetAggregateMediaBinding(func(id int64) AggregateMediaBinding {
		return AggregateMediaBinding{Enabled: id == a.ID}
	})
	check(AggregateImages, `{}`, 10)
	check(AggregateImages, `{"size":"2K"}`, 20)
	svc.SetAggregateMediaBinding(nil)
	a.ImageRateIndependent = true
	a.ImageRateMultiplier = 0.5
	check(AggregateImages, `{"size":"4K"}`, 10)
	// B is priced per call by the channel, while A is priced per second.
	check(AggregateVideos, `{"resolution":"720p","duration":3}`, 10)
	check(AggregateVideos, `{"resolution":"720p","duration":8}`, 20)
	b.VideoRateIndependent = true
	b.VideoRateMultiplier = 2
	check(AggregateVideos, `{"resolution":"720p","duration":8}`, 10)
	b.VideoRateIndependent = false
	b.ModelPricing = []ChannelModelPricing{{Models: []string{"shared"}, BillingMode: BillingModeVideo, PerRequestPrice: new(0.01)}}
	check(AggregateVideos, `{"resolution":"720p","duration":3}`, 20)

	spec := ImageGenerationSpec("4K", 2)
	history := mediaHistoryStub{10: mediaTestSamples(spec, 5, 5, 12000), 20: mediaTestSamples(spec, 4, 0, 20000)}
	history[20] = append(history[20], mediaTestSamples(ImageGenerationSpec("1K", 1), 10, 0, 100)...)
	svc.aggregateMediaHistory = history
	key.Aggregate.Strategy = "speed"
	// Insufficient comparable samples for B. Prefer the more reliable group.
	check(AggregateImages, `{"size":"4K","n":2}`, 20)
	history[20] = append(history[20], MediaOutcome{Spec: spec, Success: true, Millis: 20000})
	history[10][0].Millis = 999999
	check(AggregateImages, `{"size":"4K","n":2}`, 10)
	key.Aggregate.Strategy = "available"
	check(AggregateImages, `{"size":"4K","n":2}`, 20)
	svc.aggregateMediaHistory = nil
	check(AggregateImages, `{"size":"4K","n":2}`, 10)
}

func TestAggregateMediaTokenPricing(t *testing.T) {
	ctx := context.Background()
	billing := NewBillingService(&config.Config{}, nil)
	gateway := &OpenAIGatewayService{billingService: billing, resolver: NewModelPricingResolver(nil, billing)}
	group := &Group{ID: 10, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Models: []string{"seedance"}, BillingMode: BillingModeToken, OutputPrice: new(0.00002)},
	}}
	key := &APIKey{Group: group, GroupID: &group.ID}
	amount, token, ok := gateway.mediaQuote(ctx, key, AggregateSeedance, "seedance", VideoGenerationSpec("720p", 5), 1)
	require.True(t, ok)
	require.True(t, token)
	require.InDelta(t, 0.02, amount, 1e-9)
}

func TestAggregateMediaMedian(t *testing.T) {
	spec := VideoGenerationSpec("720p", 8)
	samples := mediaTestSamples(spec, 6, 2, 100)
	for i := range 6 {
		samples[i].Millis = int64(i+1) * 1000
	}
	samples = append(samples, MediaOutcome{Spec: spec, Success: true})
	samples = append(samples, mediaTestSamples(VideoGenerationSpec("720p", 4), 10, 0, 10)...)
	samples = append(samples, mediaTestSamples(VideoGenerationSpec("1080p", 8), 10, 0, 20)...)
	require.Equal(t, AggregateMetric{Success: 27, Errors: 2, Latency: 3500}, mediaMetrics(samples, spec))
}
