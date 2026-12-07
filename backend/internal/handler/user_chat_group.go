package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func (h *UserHandler) GetChatGroupBindingCode(c *gin.Context)   { h.chatGroupBindingCode(c, false) }
func (h *UserHandler) ResetChatGroupBindingCode(c *gin.Context) { h.chatGroupBindingCode(c, true) }

func (h *UserHandler) chatGroupBindingCode(c *gin.Context, reset bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	code, err := h.userService.GetChatGroupBindingCode(c.Request.Context(), subject.UserID, reset)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"binding_code": code})
}
