package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"path"
)

type QualityHandler struct{ bridge *service.QualityBridge }

func NewQualityHandler(b *service.QualityBridge) *QualityHandler { return &QualityHandler{bridge: b} }
func (h *QualityHandler) Proxy(c *gin.Context) {
	endpoint := qualityd.Prefix + path.Base(c.FullPath())
	if c.Request.URL.RawQuery != "" {
		endpoint += "?" + c.Request.URL.RawQuery
	}
	res, err := h.bridge.Do(c.Request.Context(), c.Request.Method, endpoint, http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
	if err != nil {
		response.Error(c, 503, "账号质量服务未连接")
		return
	}
	defer res.Body.Close()
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "application/json")
	c.Status(res.StatusCode)
	_, _ = io.Copy(c.Writer, res.Body)
}
