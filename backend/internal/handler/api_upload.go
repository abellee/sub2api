package handler

import (
	"context"
	"net/http"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Only the control requests pass through the gateway. The client PUTs directly to R2.
func APIUpload(r2 *service.R2BucketService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		key, ok := middleware.GetAPIKeyFromContext(c)
		if !ok || key.User == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid API key"}})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
		defer cancel()
		var result any
		var err error
		if id := c.Param("id"); id != "" {
			result, err = r2.EndAPIUpload(ctx, key, id, c.Request.Method == http.MethodDelete)
		} else {
			var in struct {
				Size int64  `json:"size"`
				MIME string `json:"mime_type"`
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
			if c.ShouldBindJSON(&in) != nil {
				err = infraerrors.BadRequest("UPLOAD_REQUEST", "请提供文件字节数 size 和文件类型 mime_type")
			} else {
				result, err = r2.BeginAPIUpload(ctx, key, in.Size, in.MIME)
			}
		}
		if err != nil {
			code, body := infraerrors.ToHTTP(err)
			if code >= 500 {
				body.Message = "上传服务暂不可用，请稍后重试"
			}
			c.AbortWithStatusJSON(code, gin.H{"error": gin.H{"type": body.Reason, "message": body.Message}})
			return
		}
		if c.Request.Method == http.MethodDelete {
			c.Status(http.StatusNoContent)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
