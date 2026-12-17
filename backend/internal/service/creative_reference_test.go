package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreativeReferenceDownload(t *testing.T) {
	ctx := context.Background()
	for _, url := range []string{"http://example.test/a", "https://user@example.test/a", "https://example.test:81/a", "https://127.0.0.1/a", "https://[::1]/a", "https://169.254.169.254/a"} {
		_, err := DownloadCreativeReference(ctx, url, 10)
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
		data, err := DownloadCreativeReference(ctx, "https://example.test/a?signature=sample", 5)
		require.Equal(t, 1, calls)
		if tc.ok {
			require.NoError(t, err)
			require.Equal(t, tc.body, string(data))
		} else {
			require.Error(t, err)
		}
	}
}
