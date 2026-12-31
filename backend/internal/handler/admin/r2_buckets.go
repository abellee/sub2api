package admin

import (
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type R2BucketHandler struct{ Service *service.R2BucketService }

func NewR2BucketHandler(svc *service.R2BucketService, catalog *service.AppCatalogService) *R2BucketHandler {
	svc.Start(catalog)
	return &R2BucketHandler{svc}
}
func (h *R2BucketHandler) Accounts(c *gin.Context) {
	ctx := c.Request.Context()
	accounts, err := h.Service.Accounts(ctx)
	if response.ErrorFrom(c, err) {
		return
	}
	settings, err := h.Service.Settings(ctx)
	if !response.ErrorFrom(c, err) {
		response.Success(c, struct {
			service.R2Settings
			Accounts []service.R2Account `json:"accounts"`
			Capacity int64               `json:"capacity"`
		}{settings, accounts, service.R2DefaultCapacity})
	}
}
func (h *R2BucketHandler) Interval(c *gin.Context) {
	var in struct {
		Minutes          int                    `json:"minutes"`
		CleanupMinutes   *int                   `json:"cleanup_minutes"`
		API              *service.R2APISettings `json:"api_upload"`
		RetentionMinutes *int                   `json:"retention_minutes"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请填写正确的分钟数")
		return
	}
	if !response.ErrorFrom(c, h.Service.SetSettings(c.Request.Context(), in.Minutes, in.CleanupMinutes, in.RetentionMinutes, in.API)) {
		response.Success(c, nil)
	}
}
func (h *R2BucketHandler) Buckets(c *gin.Context) {
	snap, err := h.Service.Snapshot(c.Request.Context(), c.Param("accountID"), c.Query("refresh") == "1")
	if !response.ErrorFrom(c, err) {
		response.Success(c, snap)
	}
}
func (h *R2BucketHandler) Save(c *gin.Context) {
	var in struct {
		service.R2Access
		Capacity int64  `json:"capacity"`
		Endpoint string `json:"endpoint" binding:"max=512"`
		S3API    string `json:"s3_api"`
		Name     string `json:"name" binding:"max=80"`
		Token    string `json:"api_token" binding:"max=2048"`
	}
	in.Capacity = service.R2DefaultCapacity
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请检查账号信息")
		return
	}
	account := service.R2Account{AccountID: c.Param("accountID"), Name: in.Name, S3API: in.S3API, Endpoint: in.Endpoint, Capacity: in.Capacity}
	_, err := h.Service.Save(c.Request.Context(), account, in.Token, in.R2Access)
	if !response.ErrorFrom(c, err) {
		h.Buckets(c)
	}
}
func (h *R2BucketHandler) Remove(c *gin.Context) {
	if !response.ErrorFrom(c, h.Service.Remove(c.Request.Context(), c.Param("accountID"))) {
		response.Success(c, nil)
	}
}
func (h *R2BucketHandler) Upload(c *gin.Context) {
	sub, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "请登录")
		return
	}
	owner := fmt.Sprintf("admin:%d", sub.UserID)
	ctx := c.Request.Context()
	if id := c.Param("id"); id != "" {
		link, err := h.Service.EndUpload(ctx, owner, id, c.Request.Method == "DELETE")
		if !response.ErrorFrom(c, err) {
			response.Success(c, gin.H{"url": link})
		}
		return
	}
	var in service.R2UploadRequest
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请检查文件信息")
		return
	}
	ticket, err := h.Service.BeginUpload(ctx, owner, uuid.NewString(), in, nil)
	if !response.ErrorFrom(c, err) {
		response.Success(c, ticket)
	}
}
