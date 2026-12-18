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

func NewR2BucketHandler(svc *service.R2BucketService) *R2BucketHandler {
	svc.Start()
	return &R2BucketHandler{svc}
}
func (h *R2BucketHandler) Accounts(c *gin.Context) {
	ctx := c.Request.Context()
	accounts, err := h.Service.Accounts(ctx)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"accounts": accounts, "minutes": h.Service.Interval(ctx), "capacity": service.R2Capacity})
	}
}
func (h *R2BucketHandler) Interval(c *gin.Context) {
	var in struct {
		Minutes int `json:"minutes"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请填写刷新间隔")
		return
	}
	if !response.ErrorFrom(c, h.Service.SetInterval(c.Request.Context(), in.Minutes)) {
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
		Endpoint string `json:"endpoint" binding:"max=512"`
		S3API    string `json:"s3_api"`
		Name     string `json:"name" binding:"max=80"`
		Token    string `json:"api_token" binding:"max=2048"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请检查账号信息")
		return
	}
	account := service.R2Account{AccountID: c.Param("accountID"), Name: in.Name, S3API: in.S3API, Endpoint: in.Endpoint}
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
