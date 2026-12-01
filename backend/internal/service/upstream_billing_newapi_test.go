package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type newAPIBillingHTTP func(*http.Request) (*http.Response, error)

func (f newAPIBillingHTTP) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return f(r)
}
func (f newAPIBillingHTTP) DoWithTLS(r *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return f(r)
}

func TestNewAPIBillingUsesAuthenticatedGroupRatioAndExistingSync(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprint("legacy=", legacy), func(t *testing.T) {
			rate := 0.9
			account := &Account{ID: 17, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, RateMultiplier: &rate,
				Credentials: map[string]any{"base_url": "https://upstream.example/relay/v1", "api_key": "sk-modelsecret", "upstream_billing_provider": "newapi", "upstream_billing_user_id": "42", "upstream_billing_access_token": "dashboardsecret"},
				Extra:       map[string]any{UpstreamBillingProbeEnabledExtraKey: true, UpstreamBillingRateSyncEnabledExtraKey: true, UpstreamBillingGroupSyncEnabledExtraKey: true}}
			repo := &upstreamBillingProbeAccountRepo{accounts: map[int64]*Account{17: account}}
			var paths []string
			httpStub := newAPIBillingHTTP(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "Bearer dashboardsecret", r.Header.Get("Authorization"))
				require.Equal(t, "42", r.Header.Get("New-Api-User"))
				require.Equal(t, http.MethodGet, r.Method)
				require.True(t, HTTPUpstreamRedirectsDisabled(r.Context()))
				require.Equal(t, HTTPUpstreamProfileOpenAI, HTTPUpstreamProfileFromContext(r.Context()))
				paths = append(paths, r.URL.Path)
				var body string
				switch r.URL.Path {
				case "/relay/api/user/self":
					body = `{"success":true,"data":{"id":42,"group":"vip"}}`
				case "/relay/api/token/search":
					require.Equal(t, "sk-modelsecret", r.URL.Query().Get("token"))
					token := `{"id":7,"user_id":42,"group":"discount","status":1,"key":"sk-modelsecret"}`
					if legacy {
						body = `{"success":true,"data":[` + token + `]}`
					} else {
						body = `{"success":true,"data":{"total":1,"items":[` + token + `]}}`
					}
				case "/relay/api/user/self/groups":
					body = `{"success":true,"data":{"discount":{"ratio":0.15,"desc":"VIP rate"},"auto":{"ratio":"auto","desc":"Auto"}}}`
				default:
					t.Fatalf("unexpected upstream path: %s", r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			svc := newUpstreamBillingProbeTestService(repo, httpStub, &upstreamBillingProbeSettingRepo{})
			svc.now = func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) }
			snapshot, err := svc.ProbeAccount(context.Background(), 17)
			require.NoError(t, err)
			require.Equal(t, UpstreamBillingProbeStatusOK, snapshot.Status)
			require.Equal(t, "newapi", snapshot.Data["source"])
			require.Equal(t, 0.15, snapshot.Data["effective_rate_multiplier"])
			require.Equal(t, 0.15, *account.RateMultiplier)
			require.Equal(t, "discount", account.Name)
			require.Equal(t, "VIP rate", *account.Notes)
			require.Len(t, paths, 3)
			require.NotContains(t, fmt.Sprint(snapshot), "dashboardsecret")
			require.NotContains(t, fmt.Sprint(snapshot), "modelsecret")
		})
	}
}

func TestNewAPIBillingRejectsAmbiguousOrUnverifiedKeyGroups(t *testing.T) {
	for _, tc := range []struct {
		name, raw, group string
		valid            bool
	}{
		{"default group", ` [{"id":1,"user_id":42,"status":1,"group":""}] `, "vip", true},
		{"auto group", `[{"id":1,"user_id":42,"status":1,"group":"auto"}]`, "", false},
		{"wrong owner", `[{"id":1,"user_id":43,"status":1,"group":"vip"}]`, "", false},
		{"disabled key", `[{"id":1,"user_id":42,"status":2,"group":"vip"}]`, "", false},
		{"missing key", `[]`, "", false},
		{"multiple matches", `{"total":2,"items":[{"id":1,"user_id":42,"status":1,"group":"vip"}]}`, "", false},
		{"missing total", `{"items":[{"id":1,"user_id":42,"status":1,"group":"vip"}]}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group, err := newAPITokenGroup([]byte(tc.raw), 42, "vip")
			if tc.valid {
				require.NoError(t, err)
				require.Equal(t, tc.group, group)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestNewAPIBillingFailurePreservesRateAndNeverUsesAnonymousPricing(t *testing.T) {
	for _, failure := range []string{"auth", "owner", "auto", "missing_ratio", "invalid_ratio", "redirect", "transport", "oversized"} {
		t.Run(failure, func(t *testing.T) {
			rate := 0.7
			a := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, RateMultiplier: &rate,
				Credentials: map[string]any{"base_url": "https://upstream.example/v1", "api_key": "sk-test", "upstream_billing_provider": "newapi", "upstream_billing_user_id": "42", "upstream_billing_access_token": "secret"},
				Extra:       map[string]any{UpstreamBillingProbeEnabledExtraKey: true, UpstreamBillingRateSyncEnabledExtraKey: true}}
			repo := &upstreamBillingProbeAccountRepo{accounts: map[int64]*Account{1: a}}
			svc := newUpstreamBillingProbeTestService(repo, newAPIBillingHTTP(func(r *http.Request) (*http.Response, error) {
				require.NotEqual(t, "/api/pricing", r.URL.Path)
				if failure == "transport" {
					return nil, fmt.Errorf("sensitive transport error: secret")
				}
				status, body := 200, `{"success":true,"data":{"id":42,"group":"vip"}}`
				switch r.URL.Path {
				case "/api/user/self":
					if failure == "auth" {
						status = 401
					}
					if failure == "owner" {
						body = `{"success":true,"data":{"id":43,"group":"vip"}}`
					}
					if failure == "redirect" {
						status = 302
					}
					if failure == "oversized" {
						body = strings.Repeat("x", upstreamBillingProbeMaxBodyBytes+1)
					}
				case "/api/token/search":
					group := "vip"
					if failure == "auto" {
						group = "auto"
					}
					body = fmt.Sprintf(`{"success":true,"data":[{"id":1,"user_id":42,"status":1,"group":%q}]}`, group)
				case "/api/user/self/groups":
					body = `{"success":true,"data":{}}`
					if failure == "invalid_ratio" {
						body = `{"success":true,"data":{"vip":{"ratio":-1}}}`
					}
				default:
					t.Fatal("unexpected request", r.URL.Path)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://elsewhere.invalid"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}), &upstreamBillingProbeSettingRepo{})
			snapshot, err := svc.ProbeAccount(context.Background(), 1)
			require.NoError(t, err)
			require.Equal(t, UpstreamBillingProbeStatusFailed, snapshot.Status)
			require.Equal(t, 0.7, *a.RateMultiplier)
			require.Nil(t, snapshot.SyncedRateMultiplier)
			require.NotContains(t, snapshot.LastError, "secret")
		})
	}
}
