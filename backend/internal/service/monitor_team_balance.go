package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

type TeamProvider struct {
	LowBalanceThreshold *float64 `json:"lowBalanceThreshold,omitempty"`
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Address             string   `json:"address"`
	Mode                string   `json:"mode"`
	UserID              int64    `json:"userId,omitempty"`
	LoginURL            string   `json:"loginUrl,omitempty"`
	RechargeURL         string   `json:"rechargeUrl,omitempty"`
}

type teamBalance struct {
	Amount  *float64 `json:"amount"`
	Unit    string   `json:"unit"`
	Limited bool     `json:"limited"`
}

type teamReading struct {
	config  TeamProvider // Cached separately from the key, projected by owner in teamRow.view.
	Balance *teamBalance `json:"balance,omitempty"`
	Checked int64        `json:"checked,omitempty"`
	Error   string       `json:"error,omitempty"`
	Retry   int          `json:"retry,omitempty"`
	Next    int64        `json:"next,omitempty"`
}

func (p TeamProvider) valid() bool {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 240 || p.UserID < 0 {
		return false
	}
	switch p.Mode {
	case "sub2api", "new_api_key", "new_api_user", "new_api_token":
	default:
		return false
	}
	for i, raw := range []string{p.Address, p.LoginURL, p.RechargeURL} {
		if raw == "" && i > 0 {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return false
		}
		if i == 0 && (u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || isBlockedHostname(u.Hostname())) {
			return false
		}
	}
	return true
}

func teamNumber(data gjson.Result, paths ...string) *float64 {
	for _, path := range paths {
		n, err := strconv.ParseFloat(strings.TrimSpace(data.Get(path).String()), 64)
		if err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return &n
		}
	}
	return nil
}

// Never relay an upstream body, URL or transport error to another administrator.
func (t *monitorTeam) get(ctx context.Context, p TeamProvider, path, key string) (gjson.Result, string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Address+path, nil)
	if err != nil {
		return gjson.Result{}, "请检查站点地址", false
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
		if p.Mode == "sub2api" {
			req.Header.Set("x-api-key", key)
		}
		if p.Mode == "new_api_user" && p.UserID > 0 {
			req.Header.Set("New-Api-User", strconv.FormatInt(p.UserID, 10))
		}
	}
	res, err := t.http.Do(req)
	if err != nil {
		return gjson.Result{}, "连接上游失败，请检查网络及站点地址", true
	}
	defer res.Body.Close()
	if n := res.StatusCode; n < 200 || n >= 300 {
		if n == 401 || n == 403 {
			return gjson.Result{}, "请检查凭据及查询权限", false
		}
		return gjson.Result{}, fmt.Sprintf("余额接口返回 HTTP %d", n), n == 408 || n == 429 || n >= 500
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return gjson.Result{}, "读取上游响应失败", true
	}
	if !json.Valid(body) {
		return gjson.Result{}, "余额接口未返回有效数据，请检查站点类型", false
	}
	root := gjson.ParseBytes(body)
	code := root.Get("code")
	if root.Get("success").Type == gjson.False || root.Get("isValid").Type == gjson.False || code.Type == gjson.False || (code.Type == gjson.Number && code.Int() != 0 && code.Int() != 200) {
		return gjson.Result{}, "查询被拒绝，请检查凭据和查询方式", false
	}
	if data := root.Get("data"); data.IsObject() {
		return data, "", false
	}
	return root, "", false
}

func (t *monitorTeam) unit(ctx context.Context, p TeamProvider) float64 {
	id := "unit:" + p.Address
	if v, ok := t.cache.Get(id); ok {
		return v.(float64)
	}
	v, _, _ := t.group.Do(id, func() (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		data, _, _ := t.get(ctx, p, "/api/status", "")
		unit := 500000.0
		if n := teamNumber(data, "quota_per_unit"); n != nil && *n > 0 {
			unit = *n
		}
		t.cache.Set(id, unit, time.Hour)
		return unit, nil
	})
	return v.(float64)
}

func (t *monitorTeam) probe(ctx context.Context, p TeamProvider, key string) (*teamBalance, string, bool) {
	path := "/api/usage/token/"
	switch p.Mode {
	case "sub2api":
		path = "/v1/usage"
	case "new_api_user":
		path = "/api/user/self"
	}
	data, issue, retry := t.get(ctx, p, path, key)
	if issue != "" {
		return nil, issue, retry
	}
	b := &teamBalance{Unit: "USD", Limited: p.Mode == "new_api_token" || data.Get("mode").String() == "quota_limited"}
	switch p.Mode {
	case "sub2api":
		switch unit := data.Get("unit").String(); unit {
		case "USD", "CNY", "RMB", "EUR", "JPY", "元":
			b.Unit = unit
		}
		b.Amount = teamNumber(data, "remaining", "balance", "quota.remaining")
		if b.Amount != nil && *b.Amount < 0 && !data.Get("balance").Exists() {
			b.Amount = nil
			return b, "", false
		}
	case "new_api_key":
		b.Amount = teamNumber(data, "user_quota.total_available")
		if b.Amount == nil {
			return nil, "此 Key 未开放账户余额查询，请改用个人访问令牌", false
		}
	case "new_api_user":
		b.Amount = teamNumber(data, "quota")
	case "new_api_token":
		if data.Get("unlimited_quota").Bool() {
			return b, "", false
		}
		b.Amount = teamNumber(data, "total_available", "remain_quota")
	}
	if b.Amount == nil {
		return nil, "站点未返回余额，请检查查询方式", false
	}
	if p.Mode != "sub2api" {
		*b.Amount /= t.unit(ctx, p)
	}
	return b, "", false
}
