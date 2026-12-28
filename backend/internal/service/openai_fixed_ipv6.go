package service

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const OpenAIFixedIPv6Key = "openai_fixed_ipv6"
const OpenAIIPv6PoolKey = "openai_ipv6_pool"

func hasOAuthIPv6Setting(extra map[string]any) bool {
	_, fixed := extra[OpenAIFixedIPv6Key]
	_, pool := extra[OpenAIIPv6PoolKey]
	return fixed || pool
}

var ErrOAuthIPv6Unavailable = errors.New("OAuth IPv6 unavailable or conflicting egress settings")

type oauthSourceKey struct{}

func (a *Account) validateOAuthIPv6() error {
	if !hasOAuthIPv6Setting(a.Extra) {
		return nil
	}
	if !a.IsOpenAIOAuth() || a.IsCredentialShadow() {
		return infraerrors.BadRequest("OPENAI_IPV6_INVALID", "IPv6 requires an OpenAI OAuth account")
	}
	if a.ProxyID != nil {
		return infraerrors.BadRequest("OPENAI_IPV6_PROXY_CONFLICT", "Clear the account proxy before setting IPv6")
	}
	raw, fixed := a.Extra[OpenAIFixedIPv6Key]
	if pool, ok := a.Extra[OpenAIIPv6PoolKey]; ok {
		if fixed {
			return infraerrors.BadRequest("OPENAI_IPV6_INVALID", "Choose a single IPv6 strategy")
		}
		cfg, err := parseOAuthIPv6Config(pool)
		if err != nil {
			return infraerrors.BadRequest("OPENAI_IPV6_INVALID", err.Error())
		}
		a.Extra[OpenAIIPv6PoolKey] = cfg
		return nil
	}
	ip, _ := raw.(string)
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return infraerrors.BadRequest("OPENAI_IPV6_INVALID", "Enter a public IPv6 address for this OpenAI OAuth account")
	}
	a.Extra[OpenAIFixedIPv6Key] = addr.String()
	return nil
}

func OAuthSourceIPv6(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	ip, _ := ctx.Value(oauthSourceKey{}).(string)
	return ip
}

// Bind only direct traffic. A proxy or a plugin opens its own upstream socket.
func (s *OpenAIGatewayService) bindOAuthIPv6(ctx context.Context, a *Account, proxy string) (context.Context, func(), error) {
	if a == nil || !a.IsOpenAIOAuth() || !hasOAuthIPv6Setting(a.Extra) {
		return ctx, nil, nil
	}
	if a.ProxyID != nil || proxy != "" || s.pluginManager.ShouldRouteOpenAIOAuth(a) {
		return ctx, nil, ErrOAuthIPv6Unavailable
	}
	ip := a.getExtraString(OpenAIFixedIPv6Key)
	var release func()
	if raw, pooled := a.Extra[OpenAIIPv6PoolKey]; pooled {
		ip, release = s.oauthIPv6.acquire(ctx, a.ID, raw)
	}
	if ip == "" {
		return ctx, nil, ErrOAuthIPv6Unavailable
	}
	return context.WithValue(ctx, oauthSourceKey{}, ip), release, nil
}

// A removed address must fail at bind time, without retrying over IPv4.
func OAuthIPv6Dialer(d net.Dialer, ip string) func(context.Context, string, string) (net.Conn, error) {
	addr := net.ParseIP(ip)
	if addr == nil || addr.To4() != nil || addr.IsUnspecified() {
		return func(context.Context, string, string) (net.Conn, error) { return nil, ErrOAuthIPv6Unavailable }
	}
	d.LocalAddr = &net.TCPAddr{IP: addr}
	return func(ctx context.Context, _ string, address string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp6", address)
	}
}

func (s *OpenAIGatewayService) bindWSIPv6(ctx context.Context, account *Account) (context.Context, func(), error) {
	bound, release, err := s.bindOAuthIPv6(ctx, account, "")
	if err != nil {
		_, a, _ := s.oauthConnections.start(ctx, account.ID, true)
		s.oauthConnections.result(a, 0, err)
	}
	return bound, release, err
}
