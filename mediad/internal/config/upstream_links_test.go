package config

import "testing"

func TestNormalizeUpstreamDomain(t *testing.T) {
	for _, input := range []string{" CDN.Example.COM. ", "cdn.example.com"} {
		got, err := NormalizeUpstreamDomain(input)
		if err != nil || got != "cdn.example.com" {
			t.Fatal(input, got, err)
		}
	}
	for _, input := range []string{"", "*.example.com", "https://cdn.example.com", "cdn.example.com/path", "cdn.example.com:443", "user@cdn.example.com", "cdn..example.com", "-cdn.example.com", "cdn.example.com?token=x"} {
		if _, err := NormalizeUpstreamDomain(input); err == nil {
			t.Fatal("invalid hostname accepted", input)
		}
	}
}
