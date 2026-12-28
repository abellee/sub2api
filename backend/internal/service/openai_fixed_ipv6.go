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

var ErrOAuthIPv6Unavailable = errors.New("OAuth fixed IPv6 unavailable or conflicting egress settings")

type oauthSourceKey struct{}

func (a *Account) validateOAuthIPv6() error {
	raw, ok := a.Extra[OpenAIFixedIPv6Key]
	if !ok {
		return nil
	}
	ip, _ := raw.(string)
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if !a.IsOpenAIOAuth() || a.IsCredentialShadow() || err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return infraerrors.BadRequest("OPENAI_IPV6_INVALID", "Enter a public IPv6 address for this OpenAI OAuth account")
	}
	if a.ProxyID != nil {
		return infraerrors.BadRequest("OPENAI_IPV6_PROXY_CONFLICT", "Clear the account proxy before setting a fixed IPv6 address")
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
func (a *Account) bindOAuthIPv6(ctx context.Context, proxy string, plugins *PluginManager) (context.Context, error) {
	if a == nil || !a.IsOpenAIOAuth() {
		return ctx, nil
	}
	raw, ok := a.Extra[OpenAIFixedIPv6Key]
	if !ok {
		return ctx, nil
	}
	ip, _ := raw.(string)
	if ip == "" || a.ProxyID != nil || proxy != "" || plugins.ShouldRouteOpenAIOAuth(a) {
		return ctx, ErrOAuthIPv6Unavailable
	}
	return context.WithValue(ctx, oauthSourceKey{}, ip), nil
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

func (s *OpenAIGatewayService) bindWSIPv6(ctx context.Context, account *Account) (context.Context, error) {
	bound, err := account.bindOAuthIPv6(ctx, "", s.pluginManager)
	if err != nil {
		_, a, _ := s.oauthConnections.start(ctx, account.ID, true)
		s.oauthConnections.result(a, 0, err)
	}
	return bound, err
}
