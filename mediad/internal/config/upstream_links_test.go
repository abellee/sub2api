package config

import "testing"

func TestNormalizeUpstreamDomain(t *testing.T) {
	for _, input := range []string{" CDN.Example.COM. ", "cdn.example.com"} {
		got, err := NormalizeUpstreamDomain(input)
		if err != nil || got != "example.com" {
			t.Fatal(input, got, err)
		}
	}
	for _, input := range []string{"", "*.example.com", "https://cdn.example.com", "cdn.example.com/path", "cdn.example.com:443", "user@cdn.example.com", "cdn..example.com", "-cdn.example.com", "cdn.example.com?token=x"} {
		if _, err := NormalizeUpstreamDomain(input); err == nil {
			t.Fatal("invalid hostname accepted", input)
		}
	}
}

func TestUpstreamMainDomains(t *testing.T) {
	for input, want := range map[string]string{"x.y.z.a": "z.a", "a.b.example.co.uk": "example.co.uk", "a.cloudfront.net": "cloudfront.net", "b.cloudfront.net": "cloudfront.net", "cdn.other.com": "other.com", "example.com.evil.org": "evil.org", "127.0.0.1": "127.0.0.1", "localhost": "localhost"} {
		if got := UpstreamMainDomain(input); got != want {
			t.Fatalf("%s: got %s, want %s", input, got, want)
		}
	}
}
