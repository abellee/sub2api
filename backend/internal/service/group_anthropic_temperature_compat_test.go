//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func temperatureCompatContext(cfg GroupAnthropicTemperatureCompat) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("api_key", &APIKey{Group: &Group{Platform: PlatformAnthropic, AnthropicTemperatureCompat: cfg}})
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	return c
}

func TestGroupAnthropicTemperatureCompat(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		cfg              GroupAnthropicTemperatureCompat
	}{
		{"off", `{"temperature":0.7}`, `{"temperature":0.7}`, GroupAnthropicTemperatureCompat{Temperature: 1}},
		{"replace", `{"temperature":0.7,"top_p":0.99}`, `{"temperature":1,"top_p":0.99}`, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}},
		{"zero", `{"temperature":0.7}`, `{"temperature":0}`, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 0}},
		{"custom", `{"temperature":0.7}`, `{"temperature":0.25}`, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 0.25}},
		{"omitted", `{"top_p":0.99}`, `{"top_p":0.99}`, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}},
		{"invalid type", `{"temperature":"0.7"}`, `{"temperature":"0.7"}`, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}},
		{"null", `{"temperature":null}`, `{"temperature":null}`, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			got, omit := applyGroupAnthropicTemperatureCompat(temperatureCompatContext(tc.cfg), body)
			require.False(t, omit)
			require.JSONEq(t, tc.want, string(got))
			require.Equal(t, tc.body, string(body), "keep the caller's request for retries")
		})
	}
	body := []byte(`{"temperature":0.7}`)
	for _, c := range []*gin.Context{nil, temperatureCompatContext(GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1})} {
		if c != nil {
			c.Set("api_key", &APIKey{Group: &Group{Platform: PlatformOpenAI, AnthropicTemperatureCompat: GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}}})
		}
		got, omit := applyGroupAnthropicTemperatureCompat(c, body)
		require.False(t, omit)
		require.Equal(t, body, got)
	}
}

func TestGroupTemperatureCompatRemoval(t *testing.T) {
	cfg := GroupAnthropicTemperatureCompat{Enabled: true, Remove: true, Models: []string{"client-*"}}
	c := temperatureCompatContext(cfg)
	for _, value := range []string{"0", "1", "null", `"invalid"`} {
		input := `{"model":"client-sonnet","temperature":` + value + `,"top_p":0.9,"metadata":{"temperature":1}}`
		body := []byte(input)
		got, omit := applyGroupAnthropicTemperatureCompat(c, body)
		require.True(t, omit)
		require.JSONEq(t, `{"model":"client-sonnet","top_p":0.9,"metadata":{"temperature":1}}`, string(got))
		require.Equal(t, input, string(body))
	}
	body := []byte(`{"model":"channel-sonnet","temperature":0.5}`)
	got, omit := applyGroupAnthropicTemperatureCompat(c, body)
	require.False(t, omit)
	require.Equal(t, body, got)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.Model, "client-sonnet"))
	got, omit = applyGroupAnthropicTemperatureCompat(c, body)
	require.True(t, omit)
	require.JSONEq(t, `{"model":"channel-sonnet"}`, string(got))
	cfg.AllModels = true
	got, omit = applyGroupAnthropicTemperatureCompat(temperatureCompatContext(cfg), body)
	require.True(t, omit)
	require.False(t, gjson.GetBytes(got, "temperature").Exists())
	cfg.Enabled = false
	got, omit = applyGroupAnthropicTemperatureCompat(temperatureCompatContext(cfg), body)
	require.False(t, omit)
	require.Equal(t, body, got)
}

func TestGatewayService_GroupTemperatureCompatNative(t *testing.T) {
	for _, remove := range []bool{false, true} {
		for _, passthrough := range []bool{false, true} {
			for _, mode := range []string{"sync", "stream", "count"} {
				t.Run(fmt.Sprintf("remove=%t/passthrough=%t/%s", remove, passthrough, mode), func(t *testing.T) {
					c := temperatureCompatContext(GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1, Remove: remove, Models: []string{"public-sonnet"}})
					body := []byte(fmt.Sprintf(`{"model":"public-sonnet","max_tokens":1024,"temperature":0.2,"stream":%t,"messages":[{"role":"user","content":"hello"}]}`, mode == "stream"))
					parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
					require.NoError(t, err)
					account := newAnthropicAPIKeyAccountForTest()
					account.Extra["anthropic_passthrough"] = passthrough
					account.Credentials["model_mapping"] = map[string]any{"public-sonnet": "claude-sonnet-5-5"}
					response := `{"id":"msg-1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":1}}`
					header := http.Header{"Content-Type": []string{"application/json"}}
					if mode == "stream" {
						response = namespaceToolAnthropicStream() + "\n"
						header.Set("Content-Type", "text/event-stream")
					} else if mode == "count" {
						response = `{"input_tokens":5}`
					}
					upstream := &anthropicHTTPUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(response))}}
					cfg := &config.Config{}
					svc := &GatewayService{cfg: cfg, httpUpstream: upstream, responseHeaderFilter: compileResponseHeaderFilter(cfg), rateLimitService: &RateLimitService{}, deferredService: &DeferredService{}}
					if mode == "count" {
						err = svc.ForwardCountTokens(context.Background(), c, account, parsed)
					} else {
						_, err = svc.Forward(context.Background(), c, account, parsed)
					}
					require.NoError(t, err)
					require.NotNil(t, upstream.lastReq)
					require.Equal(t, "claude-sonnet-5-5", gjson.GetBytes(upstream.lastBody, "model").String())
					if mode != "count" && !remove {
						require.Equal(t, float64(1), gjson.GetBytes(parsed.Body.Bytes(), "temperature").Float())
						require.Equal(t, float64(1), gjson.GetBytes(upstream.lastBody, "temperature").Float())
					} else {
						require.False(t, gjson.GetBytes(upstream.lastBody, "temperature").Exists())
					}
				})
			}
		}
	}
}

func TestGatewayService_GroupTemperatureCompatRetainsValidation(t *testing.T) {
	for _, tc := range []struct {
		name, extra, wantErr string
		cfg                  GroupAnthropicTemperatureCompat
	}{
		{"off", `"temperature":0.2`, "non-default temperature", GroupAnthropicTemperatureCompat{}},
		{"unsupported replacement", `"temperature":0.2`, "non-default temperature", GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 0.5}},
		{"other parameters", `"temperature":0.2,"top_k":10`, "top_k", GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}},
		{"invalid type", `"temperature":"0.2"`, "non-default temperature", GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := temperatureCompatContext(tc.cfg)
			parsed, err := ParseGatewayRequest(NewRequestBodyRef([]byte(`{"model":"claude-sonnet-5-5","messages":[],`+tc.extra+`}`)), PlatformAnthropic)
			require.NoError(t, err)
			_, err = (&GatewayService{}).Forward(context.Background(), c, newAnthropicAPIKeyAccountForTest(), parsed)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestGatewayService_GroupTemperatureCompatOpenAIBridges(t *testing.T) {
	for _, chat := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, rule := range []GroupAnthropicTemperatureCompat{{}, {Enabled: true, Temperature: 1}, {Enabled: true, Remove: true, Models: []string{"public-*"}}} {
				t.Run(fmt.Sprintf("chat=%t/stream=%t/enabled=%t/remove=%t", chat, stream, rule.Enabled, rule.Remove), func(t *testing.T) {
					c := temperatureCompatContext(rule)
					input := `"input":"hello"`
					if chat {
						input = `"messages":[{"role":"user","content":"hello"}]`
					}
					body := []byte(fmt.Sprintf(`{"model":"public-sonnet",%s,"stream":%t,"temperature":0.2}`, input, stream))
					original := append([]byte(nil), body...)
					upstream := &anthropicHTTPUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(namespaceToolAnthropicStream()))}}
					svc := &GatewayService{cfg: &config.Config{}, httpUpstream: upstream}
					account := newAnthropicAPIKeyAccountForTest()
					account.Credentials["model_mapping"] = map[string]any{"public-sonnet": "claude-sonnet-5-5"}
					var err error
					if chat {
						_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
					} else {
						_, err = svc.ForwardAsResponses(context.Background(), c, account, body, nil)
					}
					require.Equal(t, original, body)
					if !rule.Enabled {
						require.ErrorContains(t, err, "non-default temperature")
						require.Nil(t, upstream.lastReq)
						return
					}
					require.NoError(t, err)
					require.NotNil(t, upstream.lastReq)
					if rule.Remove {
						require.False(t, gjson.GetBytes(upstream.lastBody, "temperature").Exists())
					} else {
						require.Equal(t, float64(1), gjson.GetBytes(upstream.lastBody, "temperature").Float())
					}
					require.Equal(t, "claude-sonnet-5-5", gjson.GetBytes(upstream.lastBody, "model").String())
				})
			}
		}
	}
}

func TestAPIKeyAuthSnapshotGroupTemperatureCompatRoundtrip(t *testing.T) {
	id := int64(14)
	cfg := GroupAnthropicTemperatureCompat{Enabled: true, Temperature: 1, Remove: true, Models: []string{"client-*"}}
	key := &APIKey{ID: 1, UserID: 2, GroupID: &id, Key: "sk-temperature", Status: StatusActive, User: &User{ID: 2, Status: StatusActive}, Group: &Group{ID: id, Platform: PlatformAnthropic, Status: StatusActive, Hydrated: true, AnthropicTemperatureCompat: cfg}}
	svc := &APIKeyService{}
	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), key)})
	require.NoError(t, err)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))
	got, used, err := svc.applyAuthCacheEntry(key.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.Equal(t, cfg, got.Group.AnthropicTemperatureCompat)
}

func TestNormalizeGroupAnthropicTemperatureCompat(t *testing.T) {
	for _, temperature := range []float64{-0.1, 1.1, math.NaN(), math.Inf(1)} {
		_, err := normalizeGroupAnthropicTemperatureCompat(PlatformAnthropic, GroupAnthropicTemperatureCompat{Enabled: true, Temperature: temperature})
		require.Error(t, err)
	}
	for _, temperature := range []float64{0, 0.25, 1} {
		cfg := GroupAnthropicTemperatureCompat{Enabled: true, Temperature: temperature}
		got, err := normalizeGroupAnthropicTemperatureCompat(PlatformAnthropic, cfg)
		require.NoError(t, err)
		require.Equal(t, cfg, got)
	}
}

func TestGatewayService_GroupTemperatureCompatOAuth(t *testing.T) {
	for _, protocol := range []string{"messages", "chat", "responses"} {
		for _, match := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/match=%t", protocol, match), func(t *testing.T) {
				model := "claude-haiku-4-5"
				pattern := "other-*"
				if match {
					pattern = model
				}
				c := temperatureCompatContext(GroupAnthropicTemperatureCompat{Enabled: true, Remove: true, Models: []string{pattern}})
				account := &Account{ID: 205, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "test-token"}}
				input := `"messages":[{"role":"user","content":"hello"}]`
				if protocol == "responses" {
					input = `"input":"hello"`
				}
				body := []byte(fmt.Sprintf(`{"model":"%s","stream":true,"max_tokens":1024,%s}`, model, input))
				upstream := &anthropicHTTPUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(namespaceToolAnthropicStream() + "\n"))}}
				config := &config.Config{}
				svc := &GatewayService{cfg: config, httpUpstream: upstream, responseHeaderFilter: compileResponseHeaderFilter(config), rateLimitService: &RateLimitService{}, deferredService: &DeferredService{}}
				var err error
				switch protocol {
				case "chat":
					_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
				case "responses":
					_, err = svc.ForwardAsResponses(context.Background(), c, account, body, nil)
				default:
					parsed, parseErr := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
					require.NoError(t, parseErr)
					_, err = svc.Forward(context.Background(), c, account, parsed)
				}
				require.NoError(t, err)
				require.NotNil(t, upstream.lastReq)
				require.Equal(t, !match, gjson.GetBytes(upstream.lastBody, "temperature").Exists())
			})
		}
	}
}
