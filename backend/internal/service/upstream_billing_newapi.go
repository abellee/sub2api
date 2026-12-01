package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

// Dashboard credentials are separate from the model key. Never fall back to
// anonymous pricing: it can omit the user's group-specific price override.
func (s *UpstreamBillingProbeService) fetchNewAPIBilling(ctx context.Context, account *Account, base, proxy string, now time.Time) (upstreamBillingReply, error) {
	var reply upstreamBillingReply
	userID, err := strconv.ParseInt(account.GetCredential("upstream_billing_user_id"), 10, 64)
	token := strings.TrimSpace(account.GetCredential("upstream_billing_access_token"))
	if err != nil || userID <= 0 || token == "" {
		return reply, errors.New("newapi_credentials_required")
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return reply, errors.New("invalid_base_url")
	}
	baseURL.Path = strings.TrimSuffix(strings.TrimRight(baseURL.Path, "/"), "/v1")
	baseURL.RawPath, baseURL.RawQuery, baseURL.Fragment = "", "", ""
	probeCtx, cancel := context.WithTimeout(ctx, upstreamBillingProbeRequestTimeout)
	defer cancel()
	get := func(path string, query url.Values, target any) error {
		u := *baseURL
		u.Path += path
		u.RawQuery = query.Encode()
		req, e := http.NewRequestWithContext(probeCtx, http.MethodGet, u.String(), nil)
		if e != nil {
			return errors.New("request_build_failed")
		}
		profile := HTTPUpstreamProfileDefault
		if account.Platform == PlatformOpenAI {
			profile = HTTPUpstreamProfileOpenAI
		}
		req = req.WithContext(WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(req.Context(), profile)))
		account.ApplyHeaderOverrides(req.Context(), req.Header)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("New-Api-User", strconv.FormatInt(userID, 10))
		var tlsProfile *tlsfingerprint.Profile
		if s.accountTestService.tlsFPProfileService != nil {
			tlsProfile = s.accountTestService.tlsFPProfileService.ResolveTLSProfile(account)
		}
		resp, e := s.accountTestService.httpUpstream.DoWithTLS(req, proxy, account.ID, account.Concurrency, tlsProfile)
		if e != nil {
			return errors.New("request_failed")
		}
		if resp == nil || resp.Body == nil {
			return errors.New("empty_response")
		}
		defer func() { _ = resp.Body.Close() }()
		reply.status, reply.retryAfter = resp.StatusCode, retryAfter(resp.Header, now)
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			return errBillingUnsupported
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return errors.New("http_error")
		}
		body, e := io.ReadAll(io.LimitReader(resp.Body, upstreamBillingProbeMaxBodyBytes+1))
		if e != nil {
			return errors.New("response_read_failed")
		}
		if len(body) > upstreamBillingProbeMaxBodyBytes {
			return errors.New("response_too_large")
		}
		var envelope struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		if json.Unmarshal(body, &envelope) != nil || !envelope.Success || len(envelope.Data) == 0 {
			return errors.New("invalid_response")
		}
		if json.Unmarshal(envelope.Data, target) != nil {
			return errors.New("invalid_response")
		}
		return nil
	}
	var user struct {
		ID    int64  `json:"id"`
		Group string `json:"group"`
	}
	if err = get("/api/user/self", nil, &user); err != nil {
		return reply, err
	}
	if user.ID != userID || strings.TrimSpace(user.Group) == "" {
		return reply, errors.New("newapi_identity_mismatch")
	}
	var rawTokens json.RawMessage
	if strings.ContainsAny(account.GetCredential("api_key"), "%_") {
		return reply, errors.New("newapi_key_not_unique")
	}
	if err = get("/api/token/search", url.Values{"token": {account.GetCredential("api_key")}, "p": {"1"}, "page_size": {"2"}}, &rawTokens); err != nil {
		return reply, err
	}
	group, err := newAPITokenGroup(rawTokens, userID, user.Group)
	if err != nil {
		return reply, err
	}
	var groups map[string]struct {
		Ratio       json.RawMessage `json:"ratio"`
		Description string          `json:"desc"`
	}
	if err = get("/api/user/self/groups", nil, &groups); err != nil {
		return reply, err
	}
	entry, found := groups[group]
	if !found || len(entry.Ratio) == 0 || string(entry.Ratio) == "null" {
		return reply, errors.New("newapi_group_unavailable")
	}
	var rate float64
	if json.Unmarshal(entry.Ratio, &rate) != nil {
		return reply, errors.New("invalid_response")
	}
	if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return reply, errors.New("invalid_response")
	}
	// Reuse the validated snapshot/write-back path. This is the user's applicable
	// group ratio, not a model price ratio or an exchange-rate conversion.
	reply.body, err = json.Marshal(map[string]any{
		"object": "sub2api.key_billing", "schema_version": 1, "billing_scope": "token",
		"group_rate_multiplier": rate, "resolved_rate_multiplier": rate, "effective_rate_multiplier": rate,
		"peak_rate_enabled": false, "observed_at": now.UTC().Format(time.RFC3339Nano),
		"source": "newapi", "group_name": group, "group_description": entry.Description,
	})
	return reply, err
}

func newAPITokenGroup(raw json.RawMessage, userID int64, defaultGroup string) (string, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	type token struct {
		ID     int64  `json:"id"`
		UserID int64  `json:"user_id"`
		Group  string `json:"group"`
		Status int    `json:"status"`
	}
	var tokens []token
	if len(raw) > 0 && raw[0] == '[' {
		if json.Unmarshal(raw, &tokens) != nil {
			return "", errors.New("invalid_response")
		}
	} else {
		var page struct {
			Items []token `json:"items"`
			Total int     `json:"total"`
		}
		if json.Unmarshal(raw, &page) != nil || page.Total != 1 {
			return "", errors.New("newapi_key_not_unique")
		}
		tokens = page.Items
	}
	if len(tokens) != 1 || tokens[0].ID <= 0 || tokens[0].UserID != userID || tokens[0].Status != 1 {
		return "", errors.New("newapi_key_not_unique")
	}
	group := tokens[0].Group
	if group == "" {
		group = defaultGroup
	}
	if group == "auto" {
		return "", errors.New("newapi_auto_group_unsupported")
	}
	return group, nil
}
