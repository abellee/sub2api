package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// Reference links are fetched without gateway headers, cookies, proxies or redirects.
var creativeReferenceClient = &http.Client{
	Timeout:       12 * time.Second,
	Transport:     &http.Transport{DialContext: safeDialContext, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 16},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func DownloadCreativeReference(ctx context.Context, link string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil || (req.URL.Port() != "" && req.URL.Port() != "443") {
		return nil, errors.New("invalid reference link")
	}
	resp, err := creativeReferenceClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return nil, errors.New("reference unavailable or too large")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("reference too large")
	}
	return data, err
}
