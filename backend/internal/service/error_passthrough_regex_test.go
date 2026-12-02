//go:build unit

package service

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const domainErrorPattern = `(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}\b`
const emailErrorPattern = `(?i)\b[a-z0-9._%+\-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*\.[a-z]{2,63}\b`

func TestErrorPassthroughRegexMatching(t *testing.T) {
	for _, tc := range []struct {
		name, mode, body, platform string
		codes                      []int
		keywords, patterns         []string
		status                     int
		want                       bool
	}{
		{name: "HTML with bare domain", body: `<html><h1>502 Bad Gateway</h1><p>Relay.Example.COM</p></html>`, patterns: []string{domainErrorPattern}, want: true},
		{name: "protocol relative URL", body: `failed at //relay.example.com/path`, patterns: []string{domainErrorPattern}, want: true},
		{name: "email", body: `contact Support+Billing@Relay.Example.COM`, patterns: []string{emailErrorPattern}, want: true},
		{name: "parameter error", body: `quality must be low, medium, or high`, patterns: []string{domainErrorPattern, emailErrorPattern}},
		{name: "official name", body: `AWS Quick content filter blocked this reply`, patterns: []string{domainErrorPattern, emailErrorPattern}},
		{name: "official domain also matches generic pattern", body: `platform.openai.com`, patterns: []string{domainErrorPattern}, want: true},
		{name: "regex list OR", body: `relay.example.com`, patterns: []string{`never`, domainErrorPattern}, want: true},
		{name: "case preserved", body: `SecretHost`, patterns: []string{`SecretHost`}, want: true},
		{name: "case sensitive", body: `secrethost`, patterns: []string{`SecretHost`}},
		{name: "any regex", codes: []int{502}, keywords: []string{"balance"}, body: `relay.example.com`, patterns: []string{domainErrorPattern}, want: true},
		{name: "any keyword", keywords: []string{"balance"}, body: `balance`, patterns: []string{domainErrorPattern}, want: true},
		{name: "any code", codes: []int{400}, body: `quality invalid`, patterns: []string{domainErrorPattern}, want: true},
		{name: "all match", mode: model.MatchModeAll, codes: []int{400}, keywords: []string{"gateway"}, body: `gateway at relay.example.com`, patterns: []string{domainErrorPattern}, want: true},
		{name: "all wrong status", mode: model.MatchModeAll, codes: []int{502}, body: `relay.example.com`, patterns: []string{domainErrorPattern}},
		{name: "all missing keyword", mode: model.MatchModeAll, keywords: []string{"balance"}, body: `relay.example.com`, patterns: []string{domainErrorPattern}},
		{name: "all missing regex", mode: model.MatchModeAll, codes: []int{400}, keywords: []string{"quality"}, body: `quality invalid`, patterns: []string{domainErrorPattern}},
		{name: "all regex only", mode: model.MatchModeAll, body: `relay.example.com`, patterns: []string{domainErrorPattern}, want: true},
		{name: "platform restricted", platform: PlatformGemini, body: `relay.example.com`, patterns: []string{domainErrorPattern}},
		{name: "body limit", body: strings.Repeat(" ", maxBodyMatchLen) + "relay.example.com", patterns: []string{domainErrorPattern}},
		{name: "invalid cached rule skipped entirely", codes: []int{400}, body: `quality invalid`, patterns: []string{`[`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := tc.mode
			if mode == "" {
				mode = model.MatchModeAny
			}
			svc := &ErrorPassthroughService{}
			rule := &model.ErrorPassthroughRule{ID: 1, Enabled: true, MatchMode: mode, ErrorCodes: tc.codes, Keywords: tc.keywords, RegexPatterns: tc.patterns, Platforms: []string{PlatformOpenAI}}
			svc.setLocalCache([]*model.ErrorPassthroughRule{rule})
			platform := tc.platform
			if platform == "" {
				platform = PlatformOpenAI
			}
			status := tc.status
			if status == 0 {
				status = 400
			}
			require.Equal(t, tc.want, svc.MatchRule(platform, status, []byte(tc.body)) != nil)
		})
	}
}

func TestErrorPassthroughRegexSaveRefreshAndResponse(t *testing.T) {
	repo := &mockErrorPassthroughRepo{}
	cache := newMockErrorPassthroughCache(nil, false)
	svc := NewErrorPassthroughService(repo, cache)
	status, message := 502, "Service temporarily unavailable"
	rule := &model.ErrorPassthroughRule{Name: "hide domains", Enabled: true, MatchMode: model.MatchModeAny, RegexPatterns: []string{domainErrorPattern}, ResponseCode: &status, CustomMessage: &message}
	_, err := svc.Create(context.Background(), rule)
	require.NoError(t, err)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	BindErrorPassthroughService(c, svc)
	code, _, msg, matched := applyErrorPassthroughRule(c, PlatformOpenAI, 400, []byte(`{"error":{"message":"502 Bad Gateway at relay.example.com"}}`), 400, "api_error", "original")
	require.True(t, matched)
	require.Equal(t, 502, code)
	require.Equal(t, message, msg)
	require.Equal(t, "1", c.Writer.Header().Get("X-Sub2api-Error-Handled"))

	updated := *rule
	rule = &updated
	rule.RegexPatterns = []string{emailErrorPattern}
	_, err = svc.Update(context.Background(), rule)
	require.NoError(t, err)
	require.Nil(t, svc.MatchRule(PlatformOpenAI, 400, []byte("relay.example.com")))
	require.NotNil(t, svc.MatchRule(PlatformOpenAI, 400, []byte("user@relay.example.com")))
	invalid := *rule
	rule = &invalid
	rule.RegexPatterns = []string{`[`}
	_, err = svc.Update(context.Background(), rule)
	require.Error(t, err)
	require.Equal(t, []string{emailErrorPattern}, cache.rules[0].RegexPatterns)
}
