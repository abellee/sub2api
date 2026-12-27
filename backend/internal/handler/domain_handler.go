package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type DomainHandler struct{ Service *service.DomainService }

func (h *DomainHandler) Access(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	_, cfg, visible, ok := h.access(c)
	if ok {
		response.Success(c, gin.H{"visible": visible, "configured": visible && cfg.Configured})
	}
}

func (h *DomainHandler) access(c *gin.Context) (int64, service.DomainSettings, bool, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return 0, service.DomainSettings{}, false, false
	}
	cfg, err := h.Service.Settings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return 0, cfg, false, false
	}
	role, _ := middleware.GetUserRoleFromContext(c)
	return subject.UserID, cfg, cfg.Visible(subject.UserID, service.CanAccessAdmin(role)), true
}

func (h *DomainHandler) authorized(c *gin.Context) (int64, service.DomainSettings, bool) {
	uid, cfg, visible, ok := h.access(c)
	if ok && !visible {
		response.Forbidden(c, "域名服务暂未对你开放")
	}
	return uid, cfg, ok && visible
}

func (h *DomainHandler) Search(c *gin.Context) {
	_, cfg, ok := h.authorized(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	page, err := h.Service.SearchPage(c.Request.Context(), cfg, c.Query("q"))
	if response.ErrorFrom(c, err) {
		return
	}
	if c.Query("expand") == "1" {
		response.Success(c, page)
	} else {
		response.Success(c, page.Items)
	}
}

func (h *DomainHandler) Check(c *gin.Context) {
	_, cfg, ok := h.authorized(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var input struct {
		Names []string `json:"names"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "请检查域名列表")
		return
	}
	quotes, err := h.Service.CheckDomains(c.Request.Context(), cfg, input.Names)
	if !response.ErrorFrom(c, err) {
		response.Success(c, quotes)
	}
}

func (h *DomainHandler) Apply(c *gin.Context) {
	uid, cfg, ok := h.authorized(c)
	if !ok {
		return
	}
	var input service.DomainQuote
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "请确认域名与报价")
		return
	}
	id, err := h.Service.Apply(c.Request.Context(), cfg, uid, input)
	if !response.ErrorFrom(c, err) {
		response.Created(c, gin.H{"id": id})
	}
}

func (h *DomainHandler) Mine(c *gin.Context) {
	uid, _, ok := h.authorized(c)
	if ok {
		h.applications(c, uid)
	}
}

func (h *DomainHandler) applications(c *gin.Context, uid int64) {
	c.Header("Cache-Control", "private, no-store")
	page, size := response.ParsePagination(c)
	records, total, err := h.Service.Applications(c.Request.Context(), uid, c.Query("status"), page, size)
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, records, total, page, size)
	}
}

// Registered under the admin middleware only.
func (h *DomainHandler) List(c *gin.Context) { h.applications(c, 0) }

func (h *DomainHandler) Review(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var input struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "请检查申请编号和处理结果")
		return
	}
	if !response.ErrorFrom(c, h.Service.Review(c.Request.Context(), id, subject.UserID, input.Status, input.Note)) {
		response.Success(c, gin.H{"status": input.Status})
	}
}

func (h *DomainHandler) Settings(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	cfg, err := h.Service.Settings(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, cfg)
	}
}

func (h *DomainHandler) SaveSettings(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var input struct {
		service.DomainSettings
		Token string `json:"api_token"`
		Clear bool   `json:"clear_credentials"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "请检查域名设置")
		return
	}
	if !response.ErrorFrom(c, h.Service.SaveSettings(c.Request.Context(), input.DomainSettings, input.Token, input.Clear)) {
		h.Settings(c)
	}
}
