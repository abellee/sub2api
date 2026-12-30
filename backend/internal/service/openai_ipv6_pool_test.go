package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type ipv6Fixture struct {
	rows      []OAuthIPv6Account
	addresses map[ipv6Address]bool
	busyIPs   map[netip.Addr]bool
	addCount  int
	failAt    int
	checkErr  error
	readyErr  error
}

func (f *ipv6Fixture) OAuthIPv6Accounts(context.Context) ([]OAuthIPv6Account, error) {
	return f.rows, nil
}
func (f *ipv6Fixture) snapshot(context.Context) (ipv6Snapshot, error) {
	s := ipv6Snapshot{devices: map[string]bool{"eth0": true}, assigned: map[netip.Addr]bool{}, owned: maps.Clone(f.addresses)}
	for a := range f.addresses {
		s.assigned[a.IP] = true
	}
	return s, nil
}
func (f *ipv6Fixture) defaultDevice(context.Context) (string, error) { return "eth0", nil }
func (f *ipv6Fixture) add(_ context.Context, a ipv6Address) error {
	f.addCount++
	if f.failAt == f.addCount {
		return errors.New("add failed")
	}
	if _, ok := f.addresses[a]; ok {
		return errors.New("address exists")
	}
	f.addresses[a] = true
	return nil
}
func (f *ipv6Fixture) remove(_ context.Context, a ipv6Address) error {
	if !f.addresses[a] {
		return errors.New("not owned")
	}
	delete(f.addresses, a)
	return nil
}
func (f *ipv6Fixture) ready(context.Context, []ipv6Address) error { return f.readyErr }
func (f *ipv6Fixture) busy(context.Context) (map[netip.Addr]bool, error) {
	return maps.Clone(f.busyIPs), f.checkErr
}

func testOAuthIPv6Pool(t *testing.T, raw string) (*oauthIPv6Pool, *ipv6Fixture) {
	t.Helper()
	f := &ipv6Fixture{rows: []OAuthIPv6Account{{ID: 2, Type: AccountTypeOAuth, Pool: json.RawMessage(raw)}}, addresses: map[ipv6Address]bool{}, busyIPs: map[netip.Addr]bool{}}
	return &oauthIPv6Pool{net: f, source: f, file: filepath.Join(t.TempDir(), "state.json"), refs: map[netip.Addr]int{}, leases: map[netip.Addr]ipv6Lease{}, wake: make(chan struct{}, 1)}, f
}

func TestOAuthIPv6Status(t *testing.T) {
	ctx := t.Context()
	for _, strategy := range []string{ipv6Session, ipv6Key, ipv6Shared} {
		t.Run(strategy, func(t *testing.T) {
			p, f := testOAuthIPv6Pool(t, `{"strategy":"`+strategy+`"}`)
			limits := defaultOAuthIPv6PoolSettings()
			limits.CIDR = "2001:db8::/64"
			limits.InitialSize, limits.MinFree = 4, 1
			now := time.Now().UTC()
			require.NoError(t, p.applyPlan(ctx, now, f.rows, limits))
			caller := ipv6Caller{keyID: 2, session: "hash-1"}
			cfg := oauthIPv6Config{Strategy: strategy}
			ip, release := p.acquireFor(ctx, 2, cfg, caller)
			require.NotEmpty(t, ip)
			caller.session = "hash-2"
			other, done := p.acquireFor(ctx, 2, cfg, caller)
			require.NotEmpty(t, other)
			status := func() ipv6AddressStatus {
				v, err := p.status(ctx)
				require.NoError(t, err)
				for _, r := range v.Addresses {
					if r.IP.String() == ip {
						return r
					}
				}
				t.Fatal("missing address")
				return ipv6AddressStatus{}
			}
			active := status()
			require.Positive(t, active.Since)
			if strategy == ipv6Session {
				require.NotEqual(t, ip, other)
				require.Equal(t, "hash-1", active.Session)
				require.Equal(t, int64(2), active.Key)
			} else {
				require.Equal(t, ip, other)
				require.Len(t, active.Clients, 2)
			}
			if strategy == ipv6Shared {
				require.Equal(t, now.Unix()+3600, active.Due)
			} else {
				require.Zero(t, active.Due)
			}
			done()
			release()
			idle := status()
			require.Empty(t, idle.Clients)
			require.Equal(t, active.Since, idle.Since)
			if strategy != ipv6Shared {
				require.Equal(t, idle.Last+3600, idle.Due)
			}
			require.NoError(t, p.applyPlan(ctx, now.Add(time.Second), f.rows, limits))
			reload := newIPv6Pool(p.file)
			require.NoError(t, reload.load())
			require.Equal(t, active.Since, reload.leases[active.IP].Since.Unix())
		})
	}
}

func TestOAuthIPv6PoolValidation(t *testing.T) {
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, bad := range []string{
		`{}`, `{"strategy":"shared","cidr":"2001:db8::/127"}`, `{"strategy":"shared","cidr":"2001:db8::/64","interval_minutes":0}`,
		`{"strategy":"key","cidr":"127.0.0.1/8"}`, `{"strategy":"session","cidr":"fd00::/64"}`,
		`{"strategy":"rotation","cidr":"2001:db8::/121"}`, `{"strategy":"rotation","cidr":"2001:db8::/64","interval_minutes":0}`,
		`{"strategy":"session","cidr":"2001:db8::/128"}`, `{"strategy":"shared","cidr":"2001:db8::/64","interface":"eth0;test"}`,
	} {
		a.Extra = map[string]any{OpenAIIPv6PoolKey: json.RawMessage(bad)}
		require.Error(t, a.validateOAuthIPv6(), bad)
	}
	a.Extra = map[string]any{OpenAIIPv6PoolKey: map[string]any{"strategy": "shared", "cidr": " 2001:db8::1/64 "}}
	require.NoError(t, a.validateOAuthIPv6())
	cfg := a.Extra[OpenAIIPv6PoolKey].(oauthIPv6Config)
	require.Equal(t, "2001:db8::/64", cfg.CIDR)
	require.Equal(t, 60, cfg.IntervalMinutes)
	a.Extra[OpenAIFixedIPv6Key] = "2001:db8::1"
	require.Error(t, a.validateOAuthIPv6())
	delete(a.Extra, OpenAIFixedIPv6Key)
	a.ProxyID = new(int64)
	require.Error(t, a.validateOAuthIPv6())
	a.ProxyID = nil
	a.Type = AccountTypeAPIKey
	require.NoError(t, a.validateOAuthIPv6())
	a.Type = AccountTypeOAuth
	a.Platform = PlatformAnthropic
	require.Error(t, a.validateOAuthIPv6())
}

type ipv6SettingsRepo struct {
	SettingRepository
	value string
}

func (r *ipv6SettingsRepo) GetValue(context.Context, string) (string, error) { return r.value, nil }

func configureIPv6Test(t *testing.T, p *oauthIPv6Pool, limits OAuthIPv6PoolSettings) {
	t.Helper()
	data, err := json.Marshal(limits)
	require.NoError(t, err)
	p.settings = &SettingService{settingRepo: &ipv6SettingsRepo{value: string(data)}}
}

func ipv6TestAccount(row OAuthIPv6Account) *Account {
	return &Account{ID: row.ID, Platform: PlatformOpenAI, Type: row.Type, Extra: map[string]any{OpenAIIPv6PoolKey: row.Pool}}
}

func TestOAuthIPv6GlobalScope(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	p, f := testOAuthIPv6Pool(t, `{"strategy":"key"}`)
	f.rows = append(f.rows,
		OAuthIPv6Account{ID: 3, Type: AccountTypeAPIKey, Pool: json.RawMessage(`{"strategy":"key"}`)},
		OAuthIPv6Account{ID: 4, Type: AccountTypeAPIKey, Pool: json.RawMessage(`{"strategy":"shared","cidr":"2001:db8:1::/64","interval_minutes":50}`)})
	settings := defaultOAuthIPv6PoolSettings()
	settings.CIDR, settings.Interface, settings.IntervalMinutes = "2001:db8::/64", "eth0", 5
	upstream := &ipv6HTTPStub{}
	g := &OpenAIGatewayService{oauthIPv6: p, httpUpstream: upstream}
	apply := func(scope string, elapsed time.Duration) {
		settings.Scope = scope
		configureIPv6Test(t, p, settings)
		require.NoError(t, p.reconcile(ctx, now.Add(elapsed)))
	}
	lookup := func(i int) string {
		a := ipv6TestAccount(f.rows[i])
		bound, done, err := g.bindWSIPv6(WithOAuthIPv6Session(ctx, a, 2, "ws"), a)
		require.NoError(t, err)
		if done != nil {
			done()
		}
		return OAuthSourceIPv6(bound)
	}
	apply(AccountTypeOAuth, 0)
	key := lookup(0)
	require.NotEmpty(t, key)
	require.Empty(t, lookup(1))
	apply("all", time.Minute)
	require.Len(t, p.state.Batches, 1)
	require.Equal(t, key, lookup(1))
	shared := lookup(2)
	require.NotEmpty(t, shared)
	require.NotEqual(t, key, shared)
	require.True(t, netip.MustParsePrefix(settings.CIDR).Contains(netip.MustParseAddr(shared)))
	a := ipv6TestAccount(f.rows[1])
	req := httptest.NewRequestWithContext(WithOAuthIPv6Session(ctx, a, 2, "http"), http.MethodGet, "https://example.test/", nil)
	resp, err := g.doOpenAIUpstream(req, "", a)
	require.NoError(t, err)
	require.Equal(t, key, upstream.ip)
	require.Equal(t, 1, p.refs[netip.MustParseAddr(key)])
	stats := func() OAuthConnectionStats {
		return g.oauthConnections.snapshot(a.ID, time.Time{}, time.Now().Add(time.Minute))
	}
	require.Zero(t, stats().HTTP)
	_, err = io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Empty(t, p.refs)
	require.NoError(t, resp.Body.Close())
	require.Empty(t, p.refs)
	_, err = g.doOpenAIUpstream(req, "http://proxy.test", a)
	require.ErrorIs(t, err, ErrOAuthIPv6Unavailable)
	require.Zero(t, stats().Failures)
	tester := &AccountTestService{openaiGatewayService: g}
	resp, err = tester.doOpenAIAccountTestUpstream(httptest.NewRequest(http.MethodGet, "https://example.test/", nil), "", a, true, "gpt-5")
	require.NoError(t, err)
	require.NotEmpty(t, upstream.ip)
	require.NotEqual(t, key, upstream.ip)
	require.NoError(t, resp.Body.Close())
	require.Empty(t, p.refs)
	apply(AccountTypeAPIKey, 6*time.Minute)
	require.Empty(t, lookup(0))
	require.Equal(t, key, lookup(1))
	require.NotEqual(t, shared, lookup(2))
	f.rows = f.rows[1:]
	apply(AccountTypeOAuth, 7*time.Minute)
	require.Empty(t, f.addresses)
	apply(AccountTypeOAuth, 8*time.Minute)
	resp, err = g.doOpenAIUpstream(req, "", a)
	require.NoError(t, err)
	require.Empty(t, upstream.ip)
	require.NoError(t, resp.Body.Close())
	apply("all", 9*time.Minute)
	require.NotEmpty(t, lookup(0))
}

func TestOAuthIPv6BrandSelection(t *testing.T) {
	settings := defaultOAuthIPv6PoolSettings()
	for brand, model := range map[string]string{
		PlatformOpenAI: "gpt-5", PlatformAnthropic: "anthropic/claude-sonnet-4", PlatformGemini: "models/gemini-2.5-pro",
		PlatformGrok: "grok-4", PlatformKimi: "kimi-k2", PlatformZhipu: "glm-4", PlatformDeepseek: "deepseek-chat",
		PlatformMiniMax: "MiniMax-M2", PlatformTypeSafe: "jev-latest", "other": "custom-private-model",
	} {
		settings.ModelBrands = []string{brand, brand}
		require.NoError(t, settings.validate())
		require.Equal(t, []string{brand}, settings.ModelBrands)
		require.True(t, settings.matchesModel(model), model)
		require.Equal(t, brand == PlatformOpenAI, settings.matchesModel("text-embedding-3-small"))
	}
	settings.ModelBrands = nil
	require.True(t, settings.matchesModel("unknown"))
	require.True(t, settings.matchesModel("gpt-5"))
}

func TestOAuthIPv6MappedModelRouting(t *testing.T) {
	p, f := testOAuthIPv6Pool(t, `{"strategy":"key"}`)
	f.rows[0].Type = AccountTypeAPIKey
	settings := defaultOAuthIPv6PoolSettings()
	settings.CIDR, settings.Scope = "2001:db8::/64", "all"
	settings.ModelBrands = []string{PlatformOpenAI, PlatformGemini}
	configureIPv6Test(t, p, settings)
	ctx := t.Context()
	require.NoError(t, p.reconcile(ctx, time.Now()))
	upstream := &ipv6HTTPStub{}
	g := &OpenAIGatewayService{cfg: &config.Config{}, oauthIPv6: p, httpUpstream: upstream}
	a := ipv6TestAccount(f.rows[0])
	a.Credentials = map[string]any{"api_key": "test", "model_mapping": map[string]any{
		"local-alias": "text-embedding-3-small", "gpt-local": "private-embedding",
	}}
	ctx = WithOAuthIPv6Session(ctx, a, 2, "")
	forward := func(model string) string {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/embeddings", nil)
		body := []byte(fmt.Sprintf(`{"model":%q,"input":"example"}`, model))
		_, err := g.ForwardEmbeddings(ctx, c, a, body, "")
		require.NoError(t, err)
		require.Empty(t, p.refs)
		return upstream.ip
	}
	require.Empty(t, forward("gpt-local"))
	require.Empty(t, p.leases)
	ip := forward("local-alias")
	require.NotEmpty(t, ip)
	require.Equal(t, ip, forward("gemini-embedding-001"))
	require.Len(t, p.leases, 1)

	ws, release, err := g.bindWSIPv6(withIPv6Model(ctx, a, "gpt-5"), a)
	require.NoError(t, err)
	require.Equal(t, ip, OAuthSourceIPv6(ws))
	require.NoError(t, g.checkWSIPv6Model(ws, a, "gemini-2.5-pro"))
	require.ErrorContains(t, g.checkWSIPv6Model(ws, a, "claude-3-opus"), "reconnect")
	release()
	ws, release, err = g.bindWSIPv6(withIPv6Model(ctx, a, "claude-3-opus"), a)
	require.NoError(t, err)
	require.Nil(t, release)
	require.Empty(t, OAuthSourceIPv6(ws))
	require.ErrorContains(t, g.checkWSIPv6Model(ws, a, "gpt-5"), "reconnect")
	settings.ModelBrands = nil
	configureIPv6Test(t, p, settings)
	require.NoError(t, p.reconcile(ctx, time.Now()))
	require.Equal(t, ip, forward("gpt-local"))
	settings.Scope = AccountTypeOAuth
	settings.ModelBrands = []string{PlatformOpenAI}
	configureIPv6Test(t, p, settings)
	require.NoError(t, p.reconcile(ctx, time.Now()))
	require.Empty(t, forward("local-alias"))
}

func TestOAuthIPv6AdminScope(t *testing.T) {
	ctx := t.Context()
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{OpenAIIPv6PoolKey: map[string]any{"strategy": "session"}}}
	s := &adminServiceImpl{}
	require.Error(t, s.validateAccountIPv6(ctx, a, nil))
	repo := &ipv6SettingsRepo{value: `{"scope":"all"}`}
	s.settingService = &SettingService{settingRepo: repo}
	require.Error(t, s.validateAccountIPv6(ctx, a, nil))
	legacy := oauthIPv6Config{Strategy: ipv6Session, CIDR: "2001:db8:1::/64"}
	require.NoError(t, s.validateAccountIPv6(ctx, a, legacy))
	require.Equal(t, legacy, a.Extra[OpenAIIPv6PoolKey])
	repo.value = `{"scope":"apikey","cidr":"2001:db8::/64"}`
	require.NoError(t, s.validateAccountIPv6(ctx, a, nil))
	require.Equal(t, oauthIPv6Config{Strategy: ipv6Session}, a.Extra[OpenAIIPv6PoolKey])
	a.Type = AccountTypeOAuth
	require.Error(t, s.validateAccountIPv6(ctx, a, nil))
	require.NoError(t, s.validateAccountIPv6(ctx, a, legacy))
	a.Extra[OpenAIIPv6PoolKey] = oauthIPv6Config{Strategy: ipv6Key}
	require.Error(t, s.validateAccountIPv6(ctx, a, legacy))
}

func TestOAuthIPv6CommonPool(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	p, f := testOAuthIPv6Pool(t, `{"strategy":"session","cidr":"2001:db8::/64"}`)
	f.rows = append(f.rows,
		OAuthIPv6Account{ID: 3, Type: AccountTypeOAuth, Pool: json.RawMessage(`{"strategy":"key","cidr":"2001:db8::/64"}`)},
		OAuthIPv6Account{ID: 4, Type: AccountTypeOAuth, Pool: json.RawMessage(`{"strategy":"key","cidr":"2001:db8::/64","interface":"eth0"}`)},
		OAuthIPv6Account{ID: 5, Type: AccountTypeOAuth, Pool: json.RawMessage(`{"strategy":"shared","cidr":"2001:db8::/64","interval_minutes":15}`)},
		OAuthIPv6Account{ID: 6, Type: AccountTypeOAuth, Pool: json.RawMessage(`{"strategy":"key","cidr":"2001:db8:1::/64"}`)})
	require.NoError(t, p.reconcile(ctx, now))
	require.Len(t, p.state.Batches, 2)
	require.Len(t, f.addresses, 200)
	gateway := &OpenAIGatewayService{oauthIPv6: p, httpUpstream: &ipv6HTTPStub{}}
	bind := func(i int, id int64, session string) string {
		a := ipv6TestAccount(f.rows[i])
		bound, release, err := gateway.bindWSIPv6(WithOAuthIPv6Session(ctx, a, id, session), a)
		require.NoError(t, err)
		release()
		return OAuthSourceIPv6(bound)
	}
	session := bind(0, 2, "a")
	require.Equal(t, session, bind(0, 2, "a"))
	require.NotEqual(t, session, bind(0, 2, "b"))
	require.NotEqual(t, session, bind(0, 3, "a"))
	key := bind(1, 2, "")
	require.NotEqual(t, session, key)
	require.Equal(t, key, bind(1, 2, "b"))
	require.Equal(t, key, bind(2, 2, "other"))
	require.NotEqual(t, key, bind(2, 3, "other"))
	require.NotEqual(t, key, bind(4, 2, "other"))
	one := bind(3, 2, "a")
	require.NotEqual(t, key, one)
	require.Equal(t, one, bind(3, 3, "b"))
	a := ipv6TestAccount(f.rows[3])
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "https://example.test/", nil)
	resp, err := gateway.doOpenAIDirectHTTP(req, "", a)
	require.NoError(t, err)
	require.NoError(t, p.reconcile(ctx, now.Add(14*time.Minute)))
	require.Equal(t, one, bind(3, 3, "b"))
	require.NoError(t, p.reconcile(ctx, now.Add(15*time.Minute)))
	require.NotEqual(t, one, bind(3, 2, "a"))
	require.Equal(t, key, bind(2, 2, "changed"))
	require.Equal(t, session, bind(0, 2, "a"))
	require.Len(t, p.state.Retired, 1)
	require.Equal(t, one, p.state.Retired[0].IP.String())
	require.NoError(t, resp.Body.Close())
	old := netip.MustParseAddr(one)
	f.busyIPs[old] = true
	require.NoError(t, p.reconcile(ctx, now.Add(16*time.Minute)))
	require.Len(t, p.state.Retired, 1)
	delete(f.busyIPs, old)
	require.NoError(t, p.reconcile(ctx, now.Add(17*time.Minute)))
	require.Empty(t, p.state.Retired)
	require.NotContains(t, f.addresses, ipv6Address{old, "eth0"})
}

func TestOAuthIPv6DynamicGrowth(t *testing.T) {
	for _, strategy := range []string{ipv6Session, ipv6Key} {
		t.Run(strategy, func(t *testing.T) {
			ctx := t.Context()
			now := time.Now().UTC()
			p, f := testOAuthIPv6Pool(t, fmt.Sprintf(`{"strategy":"%s","cidr":"2001:db8::/64"}`, strategy))
			configureIPv6Test(t, p, OAuthIPv6PoolSettings{Scope: AccountTypeOAuth, IntervalMinutes: 60, InitialSize: 3, MinFree: 2, GrowBy: 3, IdleMinutes: 10, MaxSize: 7})
			a := ipv6TestAccount(f.rows[0])
			get := func(i int) (string, func()) {
				return p.acquire(WithOAuthIPv6Session(ctx, a, int64(i), fmt.Sprint(i)), a.ID, f.rows[0].Pool)
			}
			require.NoError(t, p.reconcile(ctx, now))
			require.Len(t, f.addresses, 3)
			ips := map[string]bool{}
			first, hold := get(1)
			require.NotEmpty(t, first)
			ips[first] = true
			require.Empty(t, p.wake)
			take := func(i int) string {
				ip, done := get(i)
				require.NotEmpty(t, ip)
				require.False(t, ips[ip])
				ips[ip] = true
				done()
				return ip
			}
			second := take(2)
			require.Len(t, p.wake, 1)
			<-p.wake
			require.Equal(t, 3, f.addCount, "requests do not configure the NIC")
			require.NoError(t, p.reconcile(ctx, now.Add(time.Second)))
			require.Len(t, f.addresses, 6)
			take(3)
			take(4)
			take(5)
			require.Len(t, p.wake, 1)
			require.NoError(t, p.reconcile(ctx, now.Add(2*time.Second)))
			require.Len(t, f.addresses, 7)
			take(6)
			take(7)
			full, done := get(8)
			require.Empty(t, full)
			require.Nil(t, done)
			again, done := get(1)
			require.Equal(t, first, again)
			done()
			f.busyIPs[netip.MustParseAddr(second)] = true
			require.NoError(t, p.reconcile(ctx, now.Add(9*time.Minute)))
			require.Len(t, p.leases, 7)
			require.NoError(t, p.reconcile(ctx, now.Add(11*time.Minute)))
			require.Len(t, p.leases, 2)
			require.Len(t, f.addresses, 4)
			require.Contains(t, p.leases, netip.MustParseAddr(first))
			require.Contains(t, p.leases, netip.MustParseAddr(second))
			hold()
			delete(f.busyIPs, netip.MustParseAddr(second))
			require.NoError(t, p.reconcile(ctx, now.Add(22*time.Minute)))
			require.Empty(t, p.leases)
			require.Len(t, f.addresses, 3)
			free, release := get(8)
			require.NotEmpty(t, free)
			release()
		})
	}
}

func TestOAuthIPv6RefillFailureRestartAndCleanup(t *testing.T) {
	ctx := t.Context()
	p, f := testOAuthIPv6Pool(t, `{"strategy":"key","cidr":"2001:db8::/65"}`)
	configureIPv6Test(t, p, OAuthIPv6PoolSettings{Scope: AccountTypeOAuth, IntervalMinutes: 60, InitialSize: 2, MinFree: 2, GrowBy: 2, IdleMinutes: 60, MaxSize: 4})
	now := time.Now().UTC()
	manual := ipv6Address{netip.MustParseAddr("2001:db8::1"), "eth0"}
	f.addresses[manual] = false
	require.NoError(t, p.reconcile(ctx, now))
	a := ipv6TestAccount(f.rows[0])
	ctx = WithOAuthIPv6Session(ctx, a, 2, "")
	original, release := p.acquire(ctx, 2, f.rows[0].Pool)
	require.NotEmpty(t, original)
	release()
	old := maps.Clone(f.addresses)
	f.failAt = 4
	require.Error(t, p.reconcile(ctx, now.Add(time.Minute)))
	require.Equal(t, old, f.addresses)
	f.readyErr = errors.New("duplicate address")
	require.Error(t, p.reconcile(ctx, now.Add(2*time.Minute)))
	require.Equal(t, old, f.addresses)
	f.readyErr = nil
	require.NoError(t, p.reconcile(ctx, now.Add(3*time.Minute)))
	require.Len(t, f.addresses, 5)
	p.state = ipv6State{}
	p.leases = nil
	p.assigned = nil
	require.NoError(t, p.load())
	require.NoError(t, p.reconcile(ctx, now.Add(4*time.Minute)))
	same, finish := p.acquire(ctx, 2, f.rows[0].Pool)
	require.Equal(t, original, same)
	f.rows = nil
	f.checkErr = errors.New("socket list unavailable")
	require.Error(t, p.reconcile(ctx, now.Add(5*time.Minute)))
	require.Len(t, f.addresses, 5)
	f.checkErr = nil
	require.NoError(t, p.reconcile(ctx, now.Add(6*time.Minute)))
	require.Len(t, f.addresses, 2)
	finish()
	require.NoError(t, p.reconcile(ctx, now.Add(7*time.Minute)))
	require.Equal(t, map[ipv6Address]bool{manual: false}, f.addresses)
}

func TestOAuthIPv6ConcurrentKey(t *testing.T) {
	p, f := testOAuthIPv6Pool(t, `{"strategy":"key","cidr":"2001:db8::/64"}`)
	require.NoError(t, p.reconcile(t.Context(), time.Now()))
	f.busyIPs[p.state.Batches[0].Addresses[0].IP] = true
	want := p.state.Batches[0].Addresses[1].IP.String()
	a := ipv6TestAccount(f.rows[0])
	out := make(chan string, 32)
	for i := range 32 {
		ctx := WithOAuthIPv6Session(t.Context(), a, 2, fmt.Sprint(i))
		go func() {
			ip, release := p.acquire(ctx, 2, f.rows[0].Pool)
			if release != nil {
				release()
			}
			out <- ip
		}()
	}
	for range 32 {
		require.Equal(t, want, <-out)
	}
	require.Len(t, p.leases, 1)
	require.Empty(t, p.refs)
}

func TestOAuthIPv6AllocationExcludesOccupied(t *testing.T) {
	for _, strategy := range []string{ipv6Session, ipv6Shared, ipv6Key} {
		t.Run(strategy, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC()
			p, f := testOAuthIPv6Pool(t, fmt.Sprintf(`{"strategy":"%s","cidr":"2001:db8::/125"}`, strategy))
			ip := func(i int) netip.Addr { return netip.MustParseAddr(fmt.Sprintf("2001:db8::%d", i)) }
			f.addresses[ipv6Address{ip(1), "eth0"}] = false
			f.busyIPs[ip(2)] = true
			p.refs[ip(3)] = 1
			f.rows = append(f.rows, OAuthIPv6Account{ID: 4, Fixed: ip(4).String()})
			f.busyIPs[ip(5)] = true
			f.checkErr = errors.New("cannot check sockets")
			require.Error(t, p.reconcile(ctx, now))
			require.Zero(t, f.addCount)
			f.checkErr = nil
			f.busyIPs[ip(6)], f.busyIPs[ip(7)] = true, true
			require.Error(t, p.reconcile(ctx, now))
			require.Zero(t, f.addCount)
			require.Nil(t, p.assigned[2].batch)
			delete(f.busyIPs, ip(6))
			delete(f.busyIPs, ip(7))
			require.NoError(t, p.reconcile(ctx, now))
			for _, addr := range p.assigned[2].batch.Addresses {
				require.Contains(t, []netip.Addr{ip(6), ip(7)}, addr.IP)
			}
			got, _ := p.acquire(ctx, 2, json.RawMessage(`{"strategy":"shared","cidr":"2001:db8:1::/64"}`))
			require.Empty(t, got, "do not use the previous configuration while waiting for synchronization")
		})
	}
}

func TestOAuthIPv6SystemParsing(t *testing.T) {
	s, err := parseIPv6Snapshot([]byte(`[{"ifname":"eth0","flags":["UP"],"addr_info":[
 {"local":"2001:db8::1","prefixlen":128,"noprefixroute":true,"preferred_life_time":0},
 {"local":"2001:db8::2","prefixlen":64,"preferred_life_time":4294967295}]}]`))
	require.NoError(t, err)
	require.Len(t, s.assigned, 2)
	require.Len(t, s.owned, 1)
	ips, err := parseIPv6Sockets("tcp ESTAB 0 0 [2001:db8::1]:53423 [2001:db8::2]:443\nudp UNCONN 0 0 [fe80::1%eth0]:123 [::]:*")
	require.NoError(t, err)
	require.True(t, ips[netip.MustParseAddr("2001:db8::1")])
	require.False(t, ips[netip.MustParseAddr("2001:db8::2")])
	_, err = parseIPv6Sockets("unexpected output")
	require.Error(t, err)
}
