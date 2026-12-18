package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreativeReferenceAccess(t *testing.T) {
	ctx := context.Background()
	for _, url := range []string{"http://example.test/a", "https://user@example.test/a", "https://example.test:81/a", "https://127.0.0.1/a", "https://[::1]/a", "https://169.254.169.254/a"} {
		_, _, err := ProbeCreativeReference(ctx, url, 10)
		require.Error(t, err)
	}
	previous := creativeReferenceClient
	client := *previous
	creativeReferenceClient = &client
	defer func() { creativeReferenceClient = previous }()
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{{200, "image", true}, {200, "too long", false}, {302, "", false}, {403, "", false}} {
		calls := 0
		client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			require.Empty(t, req.Header.Get("Authorization"))
			require.Empty(t, req.Header.Get("Cookie"))
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": []string{"https://example.test/other"}}, Body: io.NopCloser(strings.NewReader(tc.body)), ContentLength: -1}, nil
		})
		data, _, err := ProbeCreativeReference(ctx, "https://example.test/a?signature=sample", 5)
		require.Equal(t, 1, calls)
		if tc.ok {
			require.NoError(t, err)
			require.Equal(t, tc.body, string(data))
		} else {
			require.Error(t, err)
		}
	}
}

func TestCreativeReferenceProbe(t *testing.T) {
	previous := creativeReferenceClient
	client := *previous
	creativeReferenceClient = &client
	defer func() { creativeReferenceClient = previous }()
	for _, tc := range []struct {
		size   int64
		length int
		ok     bool
	}{
		{200000, 200000, true}, {-1, 200000, true}, {-1, 200001, false}, {200001, 1, false}, {-1, 0, false},
	} {
		client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			require.Empty(t, r.Header.Get("Authorization"))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("a", tc.length))), ContentLength: tc.size}, nil
		})
		b, size, err := ProbeCreativeReference(context.Background(), "https://example.test/clip", 200000)
		if tc.ok {
			require.NoError(t, err)
			require.Len(t, b, 128<<10)
			require.EqualValues(t, 200000, size)
		} else {
			require.Error(t, err)
		}
	}
}

func TestCreativeReferenceRange(t *testing.T) {
	previous := creativeReferenceClient
	client := *previous
	creativeReferenceClient = &client
	defer func() { creativeReferenceClient = previous }()
	for _, tc := range []struct {
		span   string
		length int
		want   int64
	}{
		{"bytes 0-131071/200000", 131072, 200000},
		{"bytes 0-4/5", 5, 5},
		{"bytes 0-131071/200001", 131072, 0},
		{"bytes 1-5/6", 5, 0},
		{"bytes 0-4/*", 5, 0},
		{"bytes 0-4/5", 4, 0},
		{"", 5, 0},
	} {
		client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			require.Equal(t, "bytes=0-131071", req.Header.Get("Range"))
			require.Equal(t, "sig=a%2Bb&expiry=42", req.URL.RawQuery)
			return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {tc.span}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("a", tc.length))), ContentLength: int64(tc.length)}, nil
		})
		data, size, err := ProbeCreativeReference(context.Background(), "https://example.test/a?sig=a%2Bb&expiry=42", 200000)
		if tc.want == 0 {
			require.Error(t, err, tc.span)
			continue
		}
		require.NoError(t, err)
		require.Len(t, data, tc.length)
		require.Equal(t, tc.want, size)
	}
}
