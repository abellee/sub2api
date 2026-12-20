package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

var paydClient = &http.Client{
	Timeout:       12 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// The destination and internal credentials come exclusively from the deployment.
func (h *PaymentHandler) PaymentServiceConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("PAYD_INTERNAL_URL")), "/")
	target, err := url.Parse(base)
	if err != nil || target.Hostname() == "" || (target.Scheme != "https" && target.Scheme != "http") || target.User != nil || target.RawQuery != "" || target.Fragment != "" {
		response.Error(c, 503, "connection")
		return
	}
	raw, err := os.ReadFile(os.Getenv("PAYD_ADMIN_TOKEN_FILE"))
	token := strings.TrimSpace(string(raw))
	if err != nil || len(token) < 32 {
		response.Error(c, 503, "connection")
		return
	}
	var body []byte
	if c.Request.Method == http.MethodPut {
		body, err = io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
		if err != nil {
			response.BadRequest(c, "invalid")
			return
		}
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, base+"/internal/config", bytes.NewReader(body))
	if err != nil {
		response.Error(c, 503, "connection")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := paydClient.Do(req)
	if err != nil {
		response.Error(c, 502, "unavailable")
		return
	}
	defer res.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(res.Body, 64<<10))
	switch res.StatusCode {
	case http.StatusOK:
		var data struct {
			Config     json.RawMessage `json:"config"`
			Configured map[string]bool `json:"configured"`
			Ready      bool            `json:"ready"`
		}
		if decoder.Decode(&data) == nil && data.Config != nil && data.Configured != nil {
			response.Success(c, data)
			return
		}
	case 400, 409:
		var failure struct {
			Msg string `json:"msg"`
		}
		if decoder.Decode(&failure) == nil && failure.Msg != "" {
			response.Error(c, res.StatusCode, failure.Msg)
			return
		}
	case 401, 403:
		response.Error(c, 502, "connection")
		return
	}
	response.Error(c, 502, "unavailable")
}
