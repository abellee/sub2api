package service

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"
)

// HTTP counts in-flight requests (including streaming bodies). WS counts
// physical sockets, including idle pooled sockets. Neither is a slot limit.
type OAuthConnectionStats struct {
	HTTP          int        `json:"http"`
	WebSockets    int        `json:"websockets"`
	LocalIP       string     `json:"local_ip,omitempty"`
	LastAttempt   *time.Time `json:"last_attempt,omitempty"`
	LastFailure   string     `json:"last_failure,omitempty"`
	LastFailureAt *time.Time `json:"last_failure_at,omitempty"`
	Failures      int        `json:"failures"`
}

type oauthFailureBucket struct {
	minute int64
	count  int
}

type oauthAccountConnections struct {
	OAuthConnectionStats
	active map[uint64]*oauthRequestTimer
	recent []OAuthRequestLatency
	// Longest Ops window is 60 completed minutes plus the current minute.
	failures [61]oauthFailureBucket
}

type oauthConnectionMonitor struct {
	mu        sync.Mutex
	accounts  map[int64]*oauthAccountConnections
	lastSweep time.Time
	sequence  uint64
}

func (m *oauthConnectionMonitor) start(ctx context.Context, id int64, ws bool) (context.Context, *oauthAccountConnections, *oauthRequestTimer) {
	var timer *oauthRequestTimer
	m.mu.Lock()
	a := m.accountLocked(id, time.Now())
	if !ws {
		a.HTTP++
		timer = m.newRequestLocked(ctx, a, "HTTP")
	}
	m.mu.Unlock()
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		if addr, ok := info.Conn.LocalAddr().(*net.TCPAddr); ok {
			ip := addr.IP.String()
			m.mu.Lock()
			a.LocalIP = ip
			m.mu.Unlock()
		}
	}}
	if timer != nil {
		trace.GotFirstResponseByte = timer.firstResponse
	}
	return httptrace.WithClientTrace(ctx, trace), a, timer
}

func (m *oauthConnectionMonitor) accountLocked(id int64, now time.Time) *oauthAccountConnections {
	if m.accounts == nil {
		m.accounts = make(map[int64]*oauthAccountConnections)
	}
	if now.Sub(m.lastSweep) >= time.Hour {
		for key, a := range m.accounts {
			if a.HTTP == 0 && a.WebSockets == 0 && len(a.active) == 0 && now.Sub(*a.LastAttempt) > 2*time.Hour && (a.LastFailureAt == nil || now.Sub(*a.LastFailureAt) > 2*time.Hour) {
				delete(m.accounts, key)
			}
		}
		m.lastSweep = now
	}
	a := m.accounts[id]
	if a == nil {
		a = &oauthAccountConnections{}
		m.accounts[id] = a
	}
	stamp := now.UTC()
	a.LastAttempt = &stamp
	return a
}

func (m *oauthConnectionMonitor) result(a *oauthAccountConnections, status int, err error) {
	var reason string
	switch {
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, ErrOAuthIPv6Unavailable):
		reason = "unavailable"
	case status == 401 || status == 403:
		reason = "auth"
	case status == 429:
		reason = "limit"
	case status >= 500:
		reason = "server"
	case err != nil:
		reason = "network"
	default:
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	minute := now.Unix() / 60
	bucket := &a.failures[minute%int64(len(a.failures))]
	if bucket.minute != minute {
		*bucket = oauthFailureBucket{minute: minute}
	}
	bucket.count++
	a.LastFailure = reason
	a.LastFailureAt = &now
}

func (m *oauthConnectionMonitor) snapshot(id int64, start, end time.Time) OAuthConnectionStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.accounts[id]
	if a == nil {
		return OAuthConnectionStats{}
	}
	out := a.OAuthConnectionStats
	for _, bucket := range a.failures {
		if bucket.minute >= start.Unix()/60 && bucket.minute < end.Unix()/60 {
			out.Failures += bucket.count
		}
	}
	return out
}

type oauthHTTPBody struct {
	io.ReadCloser
	done func(error)
}

func (b *oauthHTTPBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.done(err)
	}
	return n, err
}

func (b *oauthHTTPBody) Close() error {
	err := b.ReadCloser.Close()
	b.done(err)
	return err
}

// The image downloader and video bridge prepare their own requests.
func (s *OpenAIGatewayService) doOpenAIDirectHTTP(req *http.Request, proxy string, account *Account) (*http.Response, error) {
	return s.observeOAuthHTTP(req, proxy, account, func(r *http.Request, p string, a *Account) (*http.Response, error) {
		return s.httpUpstream.Do(r, p, a.ID, a.Concurrency)
	})
}

func (s *OpenAIGatewayService) observeOAuthHTTP(req *http.Request, proxy string, account *Account, send func(*http.Request, string, *Account) (*http.Response, error)) (*http.Response, error) {
	if account == nil || (!account.IsOpenAIOAuth() && (!account.IsOpenAIApiKey() || account.Extra[OpenAIIPv6PoolKey] == nil)) {
		return send(req, proxy, account)
	}
	m := &s.oauthConnections
	ctx := req.Context()
	var a *oauthAccountConnections
	var timer *oauthRequestTimer
	if account.IsOpenAIOAuth() {
		ctx, a, timer = m.start(ctx, account.ID, false)
	}
	ctx, release, err := s.bindOAuthIPv6(ctx, account, proxy)
	var resp *http.Response
	if err == nil {
		resp, err = send(req.WithContext(ctx), proxy, account)
	}
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	if a != nil {
		m.result(a, status, err)
	} else if release == nil {
		return resp, err
	}
	finish := func() {
		if release != nil {
			release()
		}
		if a == nil {
			return
		}
		m.mu.Lock()
		timer.finishLocked()
		a.HTTP--
		m.mu.Unlock()
	}
	if err != nil || resp == nil || resp.Body == nil || resp.Body == http.NoBody {
		finish()
	} else {
		once := sync.Once{}
		resp.Body = &oauthHTTPBody{ReadCloser: resp.Body, done: func(readErr error) {
			once.Do(func() {
				if a != nil && status < 400 && readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(ctx.Err(), context.Canceled) {
					m.result(a, 0, readErr)
				}
				finish()
			})
		}}
	}
	return resp, err
}

func (m *oauthConnectionMonitor) dial(ctx context.Context, d openAIWSClientDialer, account *Account, url string, headers http.Header, proxy string) (openAIWSClientConn, int, http.Header, error) {
	if m == nil || account == nil || !account.IsOpenAIOAuth() {
		return d.Dial(ctx, url, headers, proxy)
	}
	ctx, a, _ := m.start(ctx, account.ID, true)
	conn, status, h, err := d.Dial(ctx, url, headers, proxy)
	if err != nil {
		m.result(a, status, err)
	} else if c, ok := conn.(*coderOpenAIWSClientConn); ok {
		m.mu.Lock()
		a.WebSockets++
		m.mu.Unlock()
		var once sync.Once
		c.onClose = func(err error) {
			once.Do(func() {
				if err != nil {
					m.result(a, 0, err)
				}
				m.mu.Lock()
				a.WebSockets--
				m.mu.Unlock()
			})
		}
	}
	return conn, status, h, err
}
