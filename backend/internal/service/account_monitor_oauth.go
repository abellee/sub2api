package service

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/gin-gonic/gin"
)

func monitorProbeUnavailable(t q.MonitorTarget, id, issue string) q.Result {
	return q.Result{Target: t.Target, ID: id, At: time.Now().Unix(), Candy: "unknown", Error: issue, Data: map[string]float64{}}
}

// Resolve authorization once per run. Only the local transport sees the token.
func (b *QualityBridge) monitorProbeInput(ctx context.Context, t q.MonitorTarget, a *Account, id string) (q.Input, string) {
	p := q.Plan{Group: t.Group, Model: t.Model, Protocol: t.Protocol, Tokens: 2048, Rounds: 1, Candy: "score", Dubias: true}
	in := q.Input{RetryDubias: t.Plan.RetryDubias, Job: q.Job{Target: t.Target, Plan: p, ID: id}, Upstream: t.Upstream}
	if !t.OAuth {
		in.URL, in.Key = a.GetOpenAIBaseURL(), a.GetOpenAIProtocolAPIKey()
		return in, ""
	}
	if !t.Available {
		return in, "账号暂不可用，本轮未检测"
	}
	g := b.gateway
	if g == nil || g.httpUpstream == nil {
		return in, "OAuth 检测通道不可用"
	}
	if a.IsShadow() {
		parent, err := resolveCredentialAccount(ctx, b.repo, a)
		if err != nil || !parent.IsCredentialUsableForShadow() {
			return in, "关联账号暂不可用"
		}
		a = parent
	}
	proxy := ""
	if a.ProxyID != nil {
		if a.Proxy == nil {
			return in, "账号代理不可用"
		}
		proxy = a.Proxy.URL()
	}
	token, _, err := g.GetAccessToken(ctx, a)
	if err != nil {
		return in, "无法获取 OAuth 授权，请检查账号授权状态"
	}
	in.Responses = func(ctx context.Context, body map[string]any, session string) (*http.Response, error) {
		if result := applyCodexOAuthTransform(body, false, false); result.Error != nil {
			return nil, result.Error
		}
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		ctx = WithHTTPUpstreamRedirectsDisabled(withIPv6Model(ctx, a, t.Upstream))
		// No incoming user request, sticky binding or user billing for a probe.
		local, err := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", nil)
		if err != nil {
			return nil, err
		}
		req, err := g.buildUpstreamRequest(ctx, &gin.Context{Request: local}, a, raw, token, true, session, false)
		if err != nil {
			return nil, err
		}
		resp, err := g.doOpenAIUpstream(req, proxy, a)
		if err != nil && resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return resp, err
	}
	return in, ""
}
