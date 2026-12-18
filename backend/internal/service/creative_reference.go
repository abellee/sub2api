package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Reference links are fetched without gateway headers, cookies, proxies or redirects.
var creativeReferenceClient = &http.Client{
	Timeout:       12 * time.Second,
	Transport:     &http.Transport{DialContext: safeDialContext, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 16},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ProbeCreativeReference reads the prefix for format checks. If a host ignores
// Range and omits the length, count the remaining bytes without buffering them.
func ProbeCreativeReference(ctx context.Context, link string, limit int64) ([]byte, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil || (req.URL.Port() != "" && req.URL.Port() != "443") {
		return nil, 0, errors.New("invalid reference link")
	}
	const prefix = 128 << 10
	req.Header.Set("Range", "bytes=0-"+strconv.Itoa(prefix-1))
	r, err := creativeReferenceClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer r.Body.Close()
	n := r.ContentLength
	switch r.StatusCode {
	case http.StatusPartialContent:
		span, total, _ := strings.Cut(r.Header.Get("Content-Range"), "/")
		n, err = strconv.ParseInt(total, 10, 64)
		if err != nil || n <= 0 || span != "bytes 0-"+strconv.FormatInt(min(n, prefix)-1, 10) {
			return nil, 0, errors.New("invalid reference range")
		}
	case http.StatusOK:
	default:
		return nil, 0, errors.New("reference unavailable")
	}
	if n > limit {
		return nil, 0, errors.New("reference too large")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, min(limit+1, prefix)))
	if err != nil {
		return nil, 0, err
	}
	if n < 0 {
		rest, err := io.Copy(io.Discard, io.LimitReader(r.Body, limit+1-int64(len(data))))
		if err != nil {
			return nil, 0, err
		}
		n = int64(len(data)) + rest
		if n > limit {
			return nil, 0, errors.New("reference too large")
		}
	}
	if n == 0 || int64(len(data)) != min(n, prefix) {
		return nil, 0, errors.New("invalid reference prefix")
	}
	return data, n, nil
}
