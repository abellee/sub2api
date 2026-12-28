package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOAuthIPv6HTTPIsolation(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		cfg := &config.Config{}
		cfg.Gateway.OpenAIHTTP2.Enabled = h2
		svc := NewHTTPUpstream(cfg).(*httpUpstreamService)
		get := func(ip string) *upstreamClientEntry {
			entry, err := svc.getClientEntryForSource("", 2, 1, service.HTTPUpstreamProfileOpenAI, false, true, ip)
			require.NoError(t, err)
			return entry
		}
		a := get("2001:db8::1")
		require.Same(t, a, get("2001:db8::1"))
		require.NotSame(t, a, get("2001:db8::2"))
		require.NotSame(t, a, get(""))
	}
}
