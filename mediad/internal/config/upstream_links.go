package config

import (
	"fmt"
	"golang.org/x/net/publicsuffix"
	"net/netip"
	"strings"
)

// Whitelisted domains cover the registrable domain and all its subdomains.
func NormalizeUpstreamDomain(domain string) (string, error) {
	host, err := normalizeHost(domain)
	if err != nil {
		return "", err
	}
	return UpstreamMainDomain(host), nil
}

func normalizeHost(domain string) (string, error) {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if domain == "" || len(domain) > 253 {
		return "", fmt.Errorf("请输入完整域名，不包含协议、端口或路径")
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("域名格式不正确")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", fmt.Errorf("请输入完整域名，不包含协议、端口或路径")
			}
		}
	}
	return domain, nil
}

func UpstreamMainDomain(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if _, err := netip.ParseAddr(host); err == nil {
		return host
	}
	suffix, icann := publicsuffix.PublicSuffix(host)
	// Private hosting suffixes belong to the same main domain (e.g. cloudfront.net).
	for !icann && strings.Contains(suffix, ".") {
		suffix = suffix[strings.IndexByte(suffix, '.')+1:]
		_, icann = publicsuffix.PublicSuffix(suffix)
	}
	if host == suffix {
		return host
	}
	prefix := strings.TrimSuffix(host, "."+suffix)
	return prefix[strings.LastIndexByte(prefix, '.')+1:] + "." + suffix
}

func normalizeUpstreamWhitelist(domains []string) ([]string, error) {
	if domains == nil {
		return nil, nil
	}
	if len(domains) > 1000 {
		return nil, fmt.Errorf("上游链接白名单最多 1000 个域名")
	}
	out := make([]string, 0, len(domains))
	seen := map[string]bool{}
	for _, domain := range domains {
		domain, err := NormalizeUpstreamDomain(domain)
		if err != nil {
			return nil, err
		}
		if !seen[domain] {
			seen[domain] = true
			out = append(out, domain)
		}
	}
	return out, nil
}

func (s *SettingsStore) Desired() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.desired
}
