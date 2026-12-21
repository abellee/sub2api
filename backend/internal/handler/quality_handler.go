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

type QualityHandler struct {
	bridge *service.QualityBridge
	admin  service.AdminService
}

func NewQualityHandler(b *service.QualityBridge, admin service.AdminService) *QualityHandler {
	return &QualityHandler{bridge: b, admin: admin}
}

func (h *QualityHandler) Admit(c *gin.Context) {
	var candidate service.QualityCandidate
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if err := c.ShouldBindJSON(&candidate); err != nil {
		response.BadRequest(c, "入组信息格式有误")
		return
	}
	id, err := h.bridge.Admit(c.Request.Context(), h.admin, candidate)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, id)
}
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
