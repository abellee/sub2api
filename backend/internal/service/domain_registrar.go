package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
	"golang.org/x/net/idna"
)

type DomainQuote struct {
	Name         string `json:"name"`
	Available    bool   `json:"available"`
	Registration string `json:"registration,omitempty"`
	Renewal      string `json:"renewal,omitempty"`
	Reason       string `json:"reason,omitempty"`
	USDToCNYRate string `json:"usd_to_cny_rate,omitempty"`
	RoundUp      bool   `json:"round_up,omitempty"`
}

type registrarDomain struct {
	Name        string `json:"name"`
	Registrable bool   `json:"registrable"`
	Tier        string `json:"tier"`
	Reason      string `json:"reason"`
	Pricing     struct {
		Currency     string `json:"currency"`
		Registration string `json:"registration_cost"`
		Renewal      string `json:"renewal_cost"`
	} `json:"pricing"`
}

var (
	errDomainProvider      = infraerrors.New(502, "DOMAIN_PROVIDER", "Cloudflare 域名查询失败，请稍后重试")
	errDomainNotConfigured = infraerrors.New(503, "DOMAIN_SETUP", "管理员尚未配置域名查询")
	errDomainName          = infraerrors.BadRequest("DOMAIN_NAME", "请输入有效的域名或关键词")
	errDomainSuffix        = infraerrors.BadRequest("DOMAIN_SUFFIX", "该域名后缀暂未开放")
	domainCost             = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,8})?$`)
)

func domainASCII(raw string) string {
	name, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if err != nil || len(name) > 253 || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return ""
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return ""
		}
	}
	return strings.ToLower(name)
}

func (cfg DomainSettings) allowed(name string) bool {
	_, suffix, ok := strings.Cut(name, ".")
	return ok && (len(cfg.Suffixes) == 0 || slices.Contains(cfg.Suffixes, suffix))
}

func (cfg DomainSettings) price(cost string) string {
	if !domainCost.MatchString(cost) {
		return ""
	}
	amount, err := decimal.NewFromString(cost)
	if err != nil || !amount.IsPositive() {
		return ""
	}
	charge := amount.Mul(cfg.Multiplier).Add(cfg.Fee)
	if cfg.USDToCNYRate.IsPositive() {
		charge = charge.Mul(cfg.USDToCNYRate)
	}
	if cfg.RoundUp {
		charge = charge.Ceil()
	} else {
		charge = charge.Round(2)
	}
	if !charge.IsPositive() || charge.GreaterThanOrEqual(decimal.New(1, 10)) {
		return ""
	}
	return charge.StringFixed(2)
}

func (cfg DomainSettings) quote(d registrarDomain) DomainQuote {
	q := DomainQuote{Name: d.Name, Reason: "unavailable"}
	switch {
	case d.Tier == "premium" || d.Reason == "domain_premium":
		q.Reason = "premium"
	case strings.HasPrefix(d.Reason, "extension_"):
		q.Reason = "unsupported"
	case d.Registrable:
		q.Reason = "no_price"
		first, renew := cfg.price(d.Pricing.Registration), cfg.price(d.Pricing.Renewal)
		if d.Pricing.Currency == "USD" && first != "" && renew != "" {
			q.Registration, q.Renewal, q.Available, q.Reason = first, renew, true, ""
			if cfg.USDToCNYRate.IsPositive() {
				q.USDToCNYRate, q.RoundUp = cfg.USDToCNYRate.String(), cfg.RoundUp
			}
		}
	}
	return q
}

// Search only suggests names. Prices and availability come exclusively from domain-check.
func (s *DomainService) registrar(ctx context.Context, cfg DomainSettings, query string, names []string) ([]registrarDomain, error) {
	if !cfg.Configured {
		return nil, errDomainNotConfigured
	}
	token, err := s.secrets.Decrypt(cfg.encrypted)
	if err != nil {
		return nil, errDomainNotConfigured
	}
	base := "https://api.cloudflare.com/client/v4/accounts/" + cfg.AccountID + "/registrar/"
	var req *http.Request
	if names == nil {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, base+"domain-search?limit=50&q="+url.QueryEscape(query), nil)
	} else {
		body, _ := json.Marshal(map[string][]string{"domains": names})
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+"domain-check", bytes.NewReader(body))
	}
	if err != nil {
		return nil, errDomainProvider
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, errDomainProvider
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return nil, infraerrors.New(502, "DOMAIN_CREDENTIALS", "请管理员检查 Cloudflare 账号和域名读取权限")
	case 429:
		return nil, infraerrors.TooManyRequests("DOMAIN_LIMIT", "查询过于频繁，请稍后再试")
	case 400:
		return nil, errDomainName
	}
	var result struct {
		Success bool `json:"success"`
		Result  struct {
			Domains []registrarDomain `json:"domains"`
		} `json:"result"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || !result.Success || result.Result.Domains == nil {
		return nil, errDomainProvider
	}
	return result.Result.Domains, nil
}

func (s *DomainService) check(ctx context.Context, cfg DomainSettings, names []string) ([]DomainQuote, error) {
	data, err := s.registrar(ctx, cfg, "", names)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]registrarDomain, len(data))
	for _, d := range data {
		d.Name = strings.ToLower(d.Name)
		byName[d.Name] = d
	}
	quotes := make([]DomainQuote, 0, len(names))
	for _, name := range names {
		d, ok := byName[name]
		if !ok {
			return nil, errDomainProvider
		}
		quotes = append(quotes, cfg.quote(d))
	}
	return quotes, nil
}

func (s *DomainService) candidates(ctx context.Context, cfg DomainSettings, query string) ([]string, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > 100 {
		return nil, errDomainName
	}
	names := []string{}
	if strings.Contains(query, ".") {
		name := domainASCII(query)
		if !strings.Contains(name, ".") {
			return nil, errDomainName
		}
		if !cfg.allowed(name) {
			return nil, errDomainSuffix
		}
		names = append(names, name)
	} else {
		suggestions, err := s.registrar(ctx, cfg, query, nil)
		if err != nil {
			return nil, err
		}
		for _, d := range suggestions {
			if name := domainASCII(d.Name); cfg.allowed(name) && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

type DomainSearchPage struct {
	Items     []DomainQuote `json:"items"`
	Remaining []string      `json:"remaining"`
}

// Group by the complete suffix, preserving Cloudflare's order within and between groups.
func (s *DomainService) SearchPage(ctx context.Context, cfg DomainSettings, query string) (DomainSearchPage, error) {
	names, err := s.candidates(ctx, cfg, query)
	if err != nil {
		return DomainSearchPage{}, err
	}
	groups := make(map[string][]string)
	var order []string
	for _, name := range names {
		_, suffix, _ := strings.Cut(name, ".")
		if groups[suffix] == nil {
			order = append(order, suffix)
		}
		groups[suffix] = append(groups[suffix], name)
	}
	names = names[:0]
	for _, suffix := range order {
		names = append(names, groups[suffix]...)
	}
	first := min(10, len(names))
	page := DomainSearchPage{Items: []DomainQuote{}, Remaining: names[first:]}
	if first > 0 {
		page.Items, err = s.check(ctx, cfg, names[:first])
	}
	return page, err
}

// Each subsequent batch comes from the browser and must respect the current suffix settings.
func (s *DomainService) CheckDomains(ctx context.Context, cfg DomainSettings, names []string) ([]DomainQuote, error) {
	if len(names) == 0 || len(names) > 20 {
		return nil, errDomainName
	}
	for i, raw := range names {
		name := domainASCII(raw)
		if !strings.Contains(name, ".") || slices.Contains(names[:i], name) {
			return nil, errDomainName
		}
		if !cfg.allowed(name) {
			return nil, errDomainSuffix
		}
		names[i] = name
	}
	return s.check(ctx, cfg, names)
}
