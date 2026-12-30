package handler

import (
	"errors"
	"io"
	"net/http"
	"path"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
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

func (h *QualityHandler) Diagnose(c *gin.Context) {
	var in service.DiagnosisRequest
	if err := c.ShouldBindQuery(&in); err != nil || c.Query("cache") == "" || c.Query("error") == "" {
		response.BadRequest(c, "请选择分组并检查排查范围和阈值")
		return
	}
	report, err := h.bridge.DiagnoseGroup(c.Request.Context(), in)
	if errors.Is(err, service.ErrDiagnosisTooLarge) {
		response.BadRequest(c, err.Error())
		return
	}
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "排查失败，请缩短时间范围后重试")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, report)
}

func (h *QualityHandler) RestoreMonitor(c *gin.Context) {
	var in struct {
		Group   int64 `binding:"required,gt=0"`
		Account int64 `binding:"required,gt=0"`
		Minutes int
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "请选择分组、账号并填写恢复时长")
		return
	}
	until, err := h.bridge.RestoreMonitor(c.Request.Context(), in.Group, in.Account, in.Minutes)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"Until": until})
}

func (h *QualityHandler) ErrorStats(c *gin.Context) {
	var in struct {
		Group   int64 `form:"group" binding:"required,gt=0"`
		Account int64 `form:"account"`
	}
	if err := c.ShouldBindQuery(&in); err != nil || c.Request.Method == http.MethodPost && in.Account <= 0 {
		response.BadRequest(c, "请选择分组和账号")
		return
	}
	if c.Request.Method == http.MethodGet {
		in.Account = 0
	}
	rows, err := h.bridge.ErrorStats(c.Request.Context(), in.Group, in.Account)
	if err != nil {
		response.Error(c, 503, "无法读取或更新报错状态")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, rows)
}
