package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type R2BucketHandler struct{ svc *service.R2BucketService }

func NewR2BucketHandler(svc *service.R2BucketService) *R2BucketHandler { return &R2BucketHandler{svc} }

func (h *R2BucketHandler) Accounts(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	accounts, err := h.svc.Accounts(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, accounts)
	}
}

func (h *R2BucketHandler) Buckets(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	buckets, err := h.svc.Buckets(c.Request.Context(), c.Param("accountID"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, buckets)
	}
}

func (h *R2BucketHandler) Save(c *gin.Context) {
	var in struct {
		Name  string `json:"name" binding:"max=80"`
		Token string `json:"api_token" binding:"required,max=2048"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "请检查账号名称和 API 令牌")
		return
	}
	account := service.R2Account{AccountID: c.Param("accountID"), Name: in.Name}
	buckets, err := h.svc.Save(c.Request.Context(), account, in.Token)
	if !response.ErrorFrom(c, err) {
		response.Success(c, buckets)
	}
}

func (h *R2BucketHandler) Remove(c *gin.Context) {
	if !response.ErrorFrom(c, h.svc.Remove(c.Request.Context(), c.Param("accountID"))) {
		response.Success(c, nil)
	}
}
