//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type threeNetworkFixture struct {
	svc                     *ThreeNetworkOptimizationService
	repo                    *mockSettingRepo
	now                     time.Time
	reset                   int64
	usedGiB                 float64
	multiplier              float64
	apiError                bool
	records                 []threeNetworkDNSRecord
	queries                 int
	patches                 int
	patchError              bool
	notifications           []map[string]any
	notificationPatchCounts []int
	notificationFailure     bool
}

func newThreeNetworkFixture(t *testing.T) *threeNetworkFixture {
	t.Helper()
	f := &threeNetworkFixture{repo: newMockSettingRepo(), now: time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC), multiplier: 1}
	f.reset = f.now.Add(2 * time.Minute).Unix()
	f.records = []threeNetworkDNSRecord{{ID: "record", Type: "A", Name: ThreeNetworkDomain, Content: threeNetworkRelayIP}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/push-api/v1/internal/notify":
			require.Equal(t, "push-test-secret", r.Header.Get("X-Push-Token"))
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			f.notifications = append(f.notifications, body)
			f.notificationPatchCounts = append(f.notificationPatchCounts, f.patches)
			if f.notificationFailure {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`{"delivered":1,"failed":0,"group":{"delivered":1,"failed":0}}`))
		case r.URL.Path == "/getServiceInfo":
			f.queries++
			require.Equal(t, http.MethodPost, r.Method)
			require.NoError(t, r.ParseForm())
			require.Equal(t, threeNetworkVEID, r.PostForm.Get("veid"))
			require.Equal(t, "kiwi-test-secret", r.PostForm.Get("api_key"))
			require.Empty(t, r.URL.RawQuery)
			if f.apiError {
				_, _ = w.Write([]byte(`{"error":700002,"message":"kiwi-test-secret"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"error": 0, "plan_monthly_data": 2000 * (1 << 30), "data_counter": f.usedGiB * (1 << 30), "monthly_data_multiplier": f.multiplier, "data_next_reset": f.reset})
		case r.URL.Path == "/zones":
			require.Equal(t, "Bearer cf-test-secret", r.Header.Get("Authorization"))
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"zone","name":"dontblockme.men"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/zones/zone/dns_records":
			require.Equal(t, ThreeNetworkDomain, r.URL.Query().Get("name"))
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": f.records})
		case r.Method == http.MethodPatch && r.URL.Path == "/zones/zone/dns_records/record":
			f.patches++
			var body map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Len(t, body, 1, "TTL and proxy settings must be preserved")
			if f.patchError {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			f.records[0].Content = body["content"]
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": f.records[0]})
		default:
			t.Errorf("unexpected API request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	f.svc = NewThreeNetworkOptimizationService(f.repo, &plainEncryptor{}, &config.Config{ThreeNetworkOptimization: config.ThreeNetworkOptimizationConfig{DirectIP: "15.204.65.44", CloudflareAPIToken: "cf-test-secret"}}, nil, nil)
	f.svc.httpClient, f.svc.kiwiURL, f.svc.cfURL = server.Client(), server.URL+"/getServiceInfo", server.URL
	f.svc.dnsConfig.PushURL, f.svc.dnsConfig.PushToken = server.URL, "push-test-secret"
	f.svc.now = func() time.Time { return f.now }
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{APIKey: "kiwi-test-secret", IntervalMinutes: 1, DirectThresholdGiB: 100})
	require.NoError(t, err)
	return f
}

func (f *threeNetworkFixture) run(t *testing.T) *ThreeNetworkStatus {
	t.Helper()
	require.NoError(t, f.svc.runDue(context.Background()))
	status, err := f.svc.Status(context.Background())
	require.NoError(t, err)
	return status
}

func TestThreeNetworkOptimizationResetWorkflow(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.usedGiB = 1900 // Equal to threshold: keep the optimized route.
	status := f.run(t)
	require.Equal(t, "optimized", status.Mode)
	require.Zero(t, f.patches)
	f.now = f.now.Add(time.Minute)
	f.usedGiB = 1901
	status = f.run(t)
	require.Equal(t, "direct", status.Mode)
	require.Equal(t, f.reset, status.NextCheckAt.Unix())
	require.Equal(t, 1, f.patches)
	f.now = time.Unix(f.reset, 0).UTC()
	f.usedGiB = 0 // A reduced counter alone does not prove the billing period advanced.
	status = f.run(t)
	require.True(t, status.WaitingForReset)
	require.Equal(t, "direct", status.Mode)
	require.Equal(t, f.now.Add(30*time.Minute), *status.NextCheckAt)
	require.Equal(t, 1, f.patches)
	queries := f.queries
	// A restart reloads the same latch and schedule rather than querying early.
	restarted := NewThreeNetworkOptimizationService(f.repo, &plainEncryptor{}, &config.Config{ThreeNetworkOptimization: f.svc.dnsConfig}, nil, nil)
	restarted.httpClient, restarted.kiwiURL, restarted.cfURL, restarted.now = f.svc.httpClient, f.svc.kiwiURL, f.svc.cfURL, f.svc.now
	f.svc = restarted
	f.now = f.now.Add(29 * time.Minute)
	f.run(t)
	require.Equal(t, queries, f.queries)
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 50})
	require.NoError(t, err)
	f.run(t)
	require.Equal(t, queries, f.queries, "saving settings must preserve the half-hour wait")
	f.now = f.now.Add(time.Minute)
	status = f.run(t)
	require.True(t, status.WaitingForReset)
	require.Equal(t, queries+1, f.queries)
	require.Equal(t, f.now.Add(30*time.Minute), *status.NextCheckAt)
	f.now = f.now.Add(30 * time.Minute)
	f.reset = f.now.Add(30 * 24 * time.Hour).Unix()
	status = f.run(t)
	require.False(t, status.WaitingForReset)
	require.Zero(t, status.DirectUntilReset)
	require.Equal(t, "optimized", status.Mode)
	require.Equal(t, threeNetworkRelayIP, f.records[0].Content)
	require.Equal(t, 2, f.patches)
	require.Equal(t, f.now.Add(5*time.Minute), *status.NextCheckAt)
}

func TestThreeNetworkOptimizationFailedResetQuery(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.usedGiB = 1950
	f.run(t)
	f.now = time.Unix(f.reset, 0).UTC()
	f.apiError = true
	status := f.run(t)
	require.True(t, status.WaitingForReset)
	require.Equal(t, f.now.Add(30*time.Minute), *status.NextCheckAt)
	require.Equal(t, "direct", status.Mode)
	require.NotEmpty(t, status.LastError)
	data, err := json.Marshal(status)
	require.NoError(t, err)
	require.NotContains(t, string(data), "kiwi-test-secret")
	require.NotContains(t, string(data), "cf-test-secret")
	require.NotContains(t, string(data), "encrypted_api_key")
	require.Equal(t, 1, f.patches)
}

func TestThreeNetworkOptimizationQuotaAndValidation(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.usedGiB, f.multiplier = 500, 2
	status := f.run(t)
	require.Equal(t, float64(4000*(1<<30)), status.Quota.TotalBytes)
	require.Equal(t, float64(1000*(1<<30)), status.Quota.UsedBytes)
	require.Equal(t, float64(3000*(1<<30)), status.Quota.RemainingBytes)
	for _, input := range []ThreeNetworkSettingsUpdate{
		{IntervalMinutes: 0, DirectThresholdGiB: 100},
		{IntervalMinutes: 1441, DirectThresholdGiB: 100},
		{IntervalMinutes: 5, DirectThresholdGiB: 0},
		{IntervalMinutes: 5, DirectThresholdGiB: -1},
	} {
		_, err := f.svc.SaveSettings(context.Background(), input)
		require.Error(t, err)
	}
	cfg, _, err := f.svc.load(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ENC:kiwi-test-secret", cfg.EncryptedAPIKey)
	_, err = f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 10, DirectThresholdGiB: 100})
	require.NoError(t, err)
	cfg, _, err = f.svc.load(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ENC:kiwi-test-secret", cfg.EncryptedAPIKey, "blank input must preserve the encrypted key")
}

func TestThreeNetworkOptimizationUnsafeDNS(t *testing.T) {
	for _, name := range []string{"missing-token", "missing-direct-ip", "proxy", "extra-ipv6", "unexpected-ip", "write-failure"} {
		t.Run(name, func(t *testing.T) {
			f := newThreeNetworkFixture(t)
			f.usedGiB = 1950
			switch name {
			case "missing-token":
				f.svc.dnsConfig.CloudflareAPIToken = ""
			case "missing-direct-ip":
				f.svc.dnsConfig.DirectIP = ""
			case "proxy":
				f.records[0].Proxied = true
			case "extra-ipv6":
				f.records = append(f.records, threeNetworkDNSRecord{Type: "AAAA", Name: ThreeNetworkDomain})
			case "unexpected-ip":
				f.records[0].Content = "192.0.2.1"
			case "write-failure":
				f.patchError = true
			}
			status := f.run(t)
			require.NotEmpty(t, status.LastError)
			require.Equal(t, "unknown", status.Mode)
			require.Equal(t, f.reset, status.DirectUntilReset)
			if name != "write-failure" {
				require.Zero(t, f.patches)
			} else {
				f.patchError = false
				f.now = f.now.Add(time.Minute)
				status = f.run(t)
				require.Equal(t, "direct", status.Mode)
				require.Empty(t, status.LastError)
			}
		})
	}
}

type threeNetworkFailStateRepo struct{ SettingRepository }

func (r threeNetworkFailStateRepo) Set(context.Context, string, string) error {
	return errors.New("database unavailable")
}

func TestThreeNetworkOptimizationPersistsBeforeDNS(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.usedGiB = 1950
	f.svc.repo = threeNetworkFailStateRepo{f.repo}
	require.Error(t, f.svc.runDue(context.Background()))
	require.Zero(t, f.patches)
}

func TestThreeNetworkOptimizationSingleton(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.svc.leader = &fakeLeaderLockCache{owners: map[string]string{threeNetworkLockKey: "peer"}}
	f.run(t)
	require.Zero(t, f.queries)
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 5, DirectThresholdGiB: 100})
	require.Error(t, err)
}

func TestThreeNetworkOptimizationDoesNotReturnBeforeReset(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.usedGiB = 1950
	f.run(t)
	originalReset := f.reset
	f.now = f.now.Add(time.Minute)
	f.reset = f.now.Add(30 * 24 * time.Hour).Unix()
	f.usedGiB = 0
	status := f.run(t)
	require.Equal(t, "direct", status.Mode)
	require.Equal(t, originalReset, status.NextCheckAt.Unix())
	f.now = time.Unix(originalReset, 0).UTC()
	status = f.run(t)
	require.Equal(t, "optimized", status.Mode)
}

func TestThreeNetworkOptimizationResetDeadlineOverridesInterval(t *testing.T) {
	f := newThreeNetworkFixture(t)
	_, err := f.svc.SaveSettings(context.Background(), ThreeNetworkSettingsUpdate{IntervalMinutes: 60, DirectThresholdGiB: 100})
	require.NoError(t, err)
	f.usedGiB = 1950
	status := f.run(t)
	require.Equal(t, f.reset, status.NextCheckAt.Unix())
}

func TestThreeNetworkOptimizationRejectsInvalidQuota(t *testing.T) {
	for _, body := range []string{
		`{"error":0}`,
		`{"error":0,"plan_monthly_data":2000,"data_counter":100,"monthly_data_multiplier":0,"data_next_reset":1797792138}`,
		`{"error":0,"plan_monthly_data":2000,"data_counter":-1,"monthly_data_multiplier":1,"data_next_reset":1797792138}`,
		`{"error":0,"plan_monthly_data":0,"data_counter":0,"monthly_data_multiplier":1,"data_next_reset":1797792138}`,
		`{"error":0,"plan_monthly_data":2000,"data_counter":0,"monthly_data_multiplier":1,"data_next_reset":0}`,
	} {
		t.Run(body, func(t *testing.T) {
			f := newThreeNetworkFixture(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer server.Close()
			f.svc.kiwiURL = server.URL
			status := f.run(t)
			require.NotEmpty(t, status.LastError)
			require.Nil(t, status.Quota)
			require.Zero(t, f.patches)
		})
	}
}

func TestThreeNetworkEndpointStatusUsesCachedDisplayDataOnly(t *testing.T) {
	f := newThreeNetworkFixture(t)
	f.usedGiB = 1950
	f.run(t)
	queries, patches := f.queries, f.patches
	status, err := f.svc.EndpointStatus(context.Background())
	require.NoError(t, err)
	require.Equal(t, "direct", status.Mode)
	require.Equal(t, float64(50*(1<<30)), status.Quota.RemainingBytes)
	require.Equal(t, f.reset, status.ResumesAt.Unix())
	require.Equal(t, f.now, status.ServerTime)
	require.Equal(t, queries, f.queries)
	require.Equal(t, patches, f.patches)
	raw, err := json.Marshal(status)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))
	require.Len(t, payload, 4)
	for _, key := range []string{"mode", "quota", "resumes_at", "server_time"} {
		require.Contains(t, payload, key)
	}
	require.NotContains(t, string(raw), "secret")
	// The original reset deadline remains authoritative while reset confirmation is pending.
	_, state, err := f.svc.load(context.Background())
	require.NoError(t, err)
	state.Quota.NextResetAt = state.Quota.NextResetAt.Add(30 * 24 * time.Hour)
	require.NoError(t, f.svc.saveState(context.Background(), state))
	status, err = f.svc.EndpointStatus(context.Background())
	require.NoError(t, err)
	require.Equal(t, f.reset, status.ResumesAt.Unix())
	delete(f.repo.data, threeNetworkStateKey)
	status, err = f.svc.EndpointStatus(context.Background())
	require.NoError(t, err)
	require.Equal(t, "unknown", status.Mode)
	require.Nil(t, status.Quota)
	require.Nil(t, status.ResumesAt)
}
