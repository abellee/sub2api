package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

type registrarTransport func(*http.Request) (*http.Response, error)

func (rt registrarTransport) RoundTrip(req *http.Request) (*http.Response, error) { return rt(req) }

type domainTestSecrets struct{}

func (domainTestSecrets) Encrypt(s string) (string, error) { return "test:" + s, nil }
func (domainTestSecrets) Decrypt(s string) (string, error) {
	return strings.TrimPrefix(s, "test:"), nil
}

func fakeDomainService(t *testing.T) *DomainService {
	t.Helper()
	s := NewDomainService(nil, domainTestSecrets{}, &UserService{})
	s.client.Transport = registrarTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "api.cloudflare.com", r.URL.Host)
		require.Equal(t, "Bearer example-token", r.Header.Get("Authorization"))
		path := "/client/v4/accounts/" + strings.Repeat("a", 32) + "/registrar/"
		var data string
		switch r.Method + " " + r.URL.Path {
		case "GET " + path + "domain-search":
			require.Equal(t, "test business", r.URL.Query().Get("q"))
			data = `[{"name":"test.com"},{"name":"test.net"},{"name":"test.com"}]`
		case "POST " + path + "domain-check":
			b, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, `{"domains":["test.com"]}`, string(b))
			data = `[{"name":"test.com","tier":"standard","registrable":true,"pricing":{"currency":"USD","registration_cost":"8.57","renewal_cost":"10.00"}}]`
		default:
			t.Fatalf("unexpected registrar request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"domains":` + data + `}}`))}, nil
	})
	return s
}

func TestDomainRegistrar(t *testing.T) {
	s := fakeDomainService(t)
	cfg := DomainSettings{Visibility: "selected", AccountID: strings.Repeat("a", 32), Configured: true, encrypted: "test:example-token", UserIDs: []int64{2}, Multiplier: decimal.New(15, -1), Fee: decimal.New(2, -1), Suffixes: []string{"com"}}
	require.True(t, cfg.Visible(2, false))
	require.False(t, cfg.Visible(10, false))
	require.True(t, cfg.Visible(10, true))
	cfg.Visibility = "all"
	require.True(t, cfg.Visible(10, false))
	for _, q := range []string{"test business", "TEST.COM."} {
		page, err := s.SearchPage(t.Context(), cfg, q)
		require.NoError(t, err)
		require.Equal(t, []DomainQuote{{Name: "test.com", Available: true, Registration: "13.06", Renewal: "15.20"}}, page.Items)
	}
	_, err := s.SearchPage(t.Context(), cfg, "test.net")
	require.ErrorIs(t, err, errDomainSuffix)
	require.False(t, cfg.allowed("a.test.com"))
	require.Empty(t, domainASCII("https://test.com"))
	d := registrarDomain{Name: "test.com", Registrable: true, Tier: "premium"}
	require.Equal(t, "premium", cfg.quote(d).Reason)
	d.Tier = "standard"
	d.Pricing.Currency = "EUR"
	require.False(t, cfg.quote(d).Available)
	d.Pricing.Currency = "USD"
	require.False(t, cfg.quote(d).Available)
	for _, v := range []string{"0", "-1", "1e45", "abc"} {
		require.Empty(t, cfg.price(v))
	}
	_, err = s.Apply(t.Context(), cfg, 2, DomainQuote{Name: "test.com", Registration: "0.01", Renewal: "15.20"})
	require.Equal(t, "DOMAIN_REQUOTE", infraerrors.FromError(err).Reason)
	s.client.Transport = registrarTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("example-token"))}, nil
	})
	_, err = s.SearchPage(t.Context(), cfg, "test.com")
	require.Equal(t, "DOMAIN_CREDENTIALS", infraerrors.FromError(err).Reason)
	require.NotContains(t, err.Error(), "example-token")
}

func TestDomainCNYPrice(t *testing.T) {
	cfg := DomainSettings{Multiplier: decimal.NewFromInt(1), USDToCNYRate: decimal.RequireFromString("7.2")}
	require.Equal(t, "75.60", cfg.price("10.50"))
	require.Equal(t, "76.00", cfg.price("10.556"))
	cfg.RoundUp = true
	require.Equal(t, "76.00", cfg.price("10.50"))
	require.Equal(t, "72.00", cfg.price("10"))
	require.Equal(t, "73.00", cfg.price("10.0001"))
	cfg.RoundUp = false
	cfg.Multiplier = decimal.RequireFromString("1.5")
	cfg.Fee = decimal.RequireFromString("0.2")
	require.Equal(t, "94.00", cfg.price("8.57")) // 13.055 × 7.2, without rounding USD first
	cfg.USDToCNYRate = decimal.NewFromInt(10000)
	require.Empty(t, cfg.price("99999999"))

	s := fakeDomainService(t)
	for _, rate := range []string{"-1", "10000.01", "0.0000001", "0"} {
		cfg.Visibility = "all"
		cfg.USDToCNYRate = decimal.RequireFromString(rate)
		cfg.RoundUp = rate == "0"
		err := s.SaveSettings(t.Context(), cfg, "", false)
		require.Equal(t, "DOMAIN_RATE", infraerrors.FromError(err).Reason)
	}
}

func TestDomainSearchBatches(t *testing.T) {
	s := fakeDomainService(t)
	cfg := DomainSettings{Configured: true, Suffixes: []string{"com", "co.uk"}, Multiplier: decimal.NewFromInt(1)}
	var batches [][]string
	s.client.Transport = registrarTransport(func(r *http.Request) (*http.Response, error) {
		var names []string
		if r.Method == http.MethodGet {
			require.Equal(t, "50", r.URL.Query().Get("limit"))
			names = []string{"one.com", "two.co.uk", "ONE.com", "hidden.net"}
			for i := range 10 {
				names = append(names, fmt.Sprintf("test%d.com", i))
			}
		} else {
			var input struct{ Domains []string }
			require.NoError(t, json.NewDecoder(r.Body).Decode(&input))
			names = input.Domains
			batches = append(batches, names)
		}
		var data []registrarDomain
		for _, name := range names {
			data = append(data, registrarDomain{Name: name})
		}
		body, err := json.Marshal(data)
		require.NoError(t, err)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"domains":` + string(body) + `}}`))}, nil
	})
	page, err := s.SearchPage(t.Context(), cfg, "test")
	require.NoError(t, err)
	require.Len(t, batches, 1)
	require.Len(t, page.Items, 10)
	require.Equal(t, "one.com", page.Items[0].Name)
	require.Equal(t, "test8.com", page.Items[9].Name)
	require.Equal(t, []string{"test9.com", "two.co.uk"}, page.Remaining)
	more, err := s.CheckDomains(t.Context(), cfg, page.Remaining)
	require.NoError(t, err)
	require.Equal(t, page.Remaining, batches[1])
	require.Equal(t, "two.co.uk", more[1].Name)
	cfg.Suffixes = []string{"com"}
	_, err = s.CheckDomains(t.Context(), cfg, page.Remaining)
	require.ErrorIs(t, err, errDomainSuffix)
	for _, names := range [][]string{nil, {"a.com", "A.com."}, {"invalid"}, make([]string, 21)} {
		_, err = s.CheckDomains(t.Context(), cfg, names)
		require.ErrorIs(t, err, errDomainName)
	}
	require.Len(t, batches, 2)
}

func TestDomainApplicationsPostgres(t *testing.T) {
	dsn := os.Getenv("DOMAIN_TEST_DSN")
	if dsn == "" {
		t.Skip("set DOMAIN_TEST_DSN for the isolated PostgreSQL test")
	}
	base, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer base.Close()
	schema := fmt.Sprintf("domains_test_%d", time.Now().UnixNano())
	_, err = base.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer func() {
		_, cleanupErr := base.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, cleanupErr)
	}()
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE users(id bigint PRIMARY KEY,email text,balance numeric(20,8),updated_at timestamptz,deleted_at timestamptz);
 CREATE TABLE redeem_codes(code varchar(32) UNIQUE,type text,value numeric(20,8),status text,used_by bigint,used_at timestamptz,notes text);
 INSERT INTO users VALUES(2,'test@example.org',20),(7,'reviewer@example.org',0);`)
	require.NoError(t, err)
	for _, file := range []string{"306_domain_service.sql", "311_domain_cny_pricing.sql"} {
		migration, err := os.ReadFile("../../migrations/" + file)
		require.NoError(t, err)
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	s := fakeDomainService(t)
	s.db = db
	var calls atomic.Int32
	s.invalidate = func(_ context.Context, uid int64) {
		if uid == 2 {
			calls.Add(1)
		}
	}
	ctx := t.Context()
	cfg, err := s.Settings(ctx)
	require.NoError(t, err)
	require.False(t, cfg.Visible(2, false))
	require.True(t, cfg.Visible(7, true))
	require.False(t, cfg.Configured)
	cfg.AccountID = strings.Repeat("a", 32)
	cfg.UserIDs = []int64{2, 2}
	cfg.Suffixes = []string{".COM", "com"}
	require.NoError(t, s.SaveSettings(ctx, cfg, "example-token", false))
	require.NoError(t, s.SaveSettings(ctx, cfg, "", false))
	cfg, err = s.Settings(ctx)
	require.NoError(t, err)
	require.Equal(t, []int64{2}, cfg.UserIDs)
	require.Equal(t, []string{"com"}, cfg.Suffixes)
	b, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NotContains(t, string(b), "example-token")
	require.Equal(t, "test:example-token", cfg.encrypted)
	q := DomainQuote{Name: "test.com", Registration: "8.57", Renewal: "10.00"}
	id, err := s.Apply(ctx, cfg, 2, q)
	require.NoError(t, err)
	_, err = s.Apply(ctx, cfg, 2, q)
	require.Equal(t, "DOMAIN_DUPLICATE", infraerrors.FromError(err).Reason)
	_, n, err := s.Applications(ctx, 7, "", 1, 20)
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, s.Review(ctx, id, 7, "rejected", "unavailable"))
	id, err = s.Apply(ctx, cfg, 2, q)
	require.NoError(t, err)
	check := func(balance string, count int) {
		var actual string
		var n int
		require.NoError(t, db.QueryRow("SELECT balance,(SELECT count(*) FROM redeem_codes) FROM users WHERE id=2").Scan(&actual, &n))
		require.Equal(t, balance, actual)
		require.Equal(t, count, n)
	}
	check("20.00000000", 0)
	_, err = db.Exec("UPDATE users SET balance=1 WHERE id=2")
	require.NoError(t, err)
	require.ErrorIs(t, s.Review(ctx, id, 7, "purchased", ""), errDomainFunds)
	check("1.00000000", 0)
	_, err = db.Exec("UPDATE users SET balance=20 WHERE id=2; ALTER TABLE redeem_codes ADD CONSTRAINT fail_ledger CHECK(value>0)")
	require.NoError(t, err)
	require.Error(t, s.Review(ctx, id, 7, "purchased", ""))
	check("20.00000000", 0)
	_, err = db.Exec("ALTER TABLE redeem_codes DROP CONSTRAINT fail_ledger")
	require.NoError(t, err)
	rows, n, err := s.Applications(ctx, 0, "pending", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Equal(t, "test@example.org", rows[0].Email)
	completed := make(chan error, 2)
	for range 2 {
		go func() { completed <- s.Review(ctx, id, 7, "purchased", "registered") }()
	}
	first, second := <-completed, <-completed
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.Error(t, second)
	require.Equal(t, "DOMAIN_CLOSED", infraerrors.FromError(second).Reason)
	check("11.43000000", 1)
	require.EqualValues(t, 1, calls.Load())
	var note string
	require.NoError(t, db.QueryRow(`SELECT notes FROM redeem_codes WHERE used_by=2 AND value=-8.57 AND type='admin_balance' AND status='used'`).Scan(&note))
	require.Contains(t, note, "test.com")
	rows, _, err = s.Applications(ctx, 2, "purchased", 1, 20)
	require.NoError(t, err)
	require.Empty(t, rows[0].Email)
	require.Nil(t, rows[0].ReviewedBy)
	require.Equal(t, "11.43000000", *rows[0].BalanceAfter)
	_, err = db.Exec(`INSERT INTO domain_applications(user_id,domain,registration,renewal)
 SELECT 2,'test'||n||'.com',1,2 FROM generate_series(1,21) n`)
	require.NoError(t, err)
	firstPage, total, err := s.Applications(ctx, 2, "", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 23, total)
	require.Len(t, firstPage, 20)
	require.Equal(t, "test21.com", firstPage[0].Domain)
	lastPage, _, err := s.Applications(ctx, 2, "", 2, 20)
	require.NoError(t, err)
	require.Len(t, lastPage, 3)
	require.Equal(t, "test1.com", lastPage[0].Domain)
	require.Equal(t, "purchased", lastPage[1].Status)
	require.Equal(t, "rejected", lastPage[2].Status)
	t.Run("CNY purchase charges the accepted quote after a rate change", func(t *testing.T) {
		s.client.Transport = registrarTransport(func(*http.Request) (*http.Response, error) {
			body := `{"success":true,"result":{"domains":[{"name":"sample.com","registrable":true,
				"pricing":{"currency":"USD","registration_cost":"10.50","renewal_cost":"12.00"}}]}}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		cfg.USDToCNYRate = decimal.RequireFromString("7.2")
		cfg.RoundUp = true
		require.NoError(t, s.SaveSettings(ctx, cfg, "", false))
		saved, err := s.Settings(ctx)
		require.NoError(t, err)
		page, err := s.SearchPage(ctx, saved, "sample.com")
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		quote := page.Items[0]
		require.Equal(t, "7.2", quote.USDToCNYRate)
		require.True(t, quote.RoundUp)
		require.Equal(t, "76.00", quote.Registration)
		require.Equal(t, "87.00", quote.Renewal)
		_, err = s.Apply(ctx, saved, 2, quote)
		require.ErrorIs(t, err, errDomainFunds)
		_, err = db.Exec("UPDATE users SET balance=100 WHERE id=2")
		require.NoError(t, err)
		stale := saved
		stale.USDToCNYRate = decimal.RequireFromString("7.21") // same rounded amounts
		_, err = s.Apply(ctx, stale, 2, quote)
		require.Equal(t, "DOMAIN_REQUOTE", infraerrors.FromError(err).Reason)
		requestID, err := s.Apply(ctx, saved, 2, quote)
		require.NoError(t, err)
		check("100.00000000", 1)

		saved.USDToCNYRate = decimal.NewFromInt(8)
		saved.RoundUp = false
		require.NoError(t, s.SaveSettings(ctx, saved, "", false))
		admin, _, err := s.Applications(ctx, 0, "pending", 1, 20)
		require.NoError(t, err)
		require.Equal(t, requestID, admin[0].ID)
		require.True(t, admin[0].CanPay)
		require.Equal(t, "76.00", admin[0].Registration)
		require.NoError(t, s.Review(ctx, requestID, 7, "purchased", ""))
		check("24.00000000", 2)
		require.NoError(t, db.QueryRow("SELECT notes FROM redeem_codes WHERE used_by=2 AND value=-76 AND type='admin_balance'").Scan(&note))
		require.Contains(t, note, "sample.com")
		history, _, err := s.Applications(ctx, 2, "purchased", 1, 20)
		require.NoError(t, err)
		require.Len(t, history, 2)
		require.Equal(t, "24.00000000", *history[0].BalanceAfter)
		require.Equal(t, "7.2", history[0].USDToCNYRate.String())
		require.True(t, history[0].RoundUp)
		require.Equal(t, "87.00", history[0].Renewal)
		require.True(t, history[1].USDToCNYRate.IsZero())
		require.Equal(t, "8.57", history[1].Registration)
	})
	require.NoError(t, s.SaveSettings(ctx, cfg, "", true))
	cfg, err = s.Settings(ctx)
	require.NoError(t, err)
	require.False(t, cfg.Configured)
	require.Empty(t, cfg.encrypted)
}
