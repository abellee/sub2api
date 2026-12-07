package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *UserHandler) SetQQGroupBinding(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "用户编号无效")
		return
	}
	var req struct {
		Bound *bool `json:"bound" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请指定绑定状态")
		return
	}
	user, err := h.userService.SetQQGroupBinding(service.WithGameplayActor(c.Request.Context(), getAdminIDFromContext(c)), id, *req.Bound)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, dto.UserFromServiceAdmin(user))
}

type BindQQGroupRequest struct {
	QQEmail    string `json:"qq_email" binding:"required,max=254"`
	GroupID    string `json:"group_id" binding:"required,max=255"`
	MemberID   string `json:"member_id" binding:"required,max=255"`
	QQNickname string `json:"qq_nickname" binding:"omitempty,max=255"`
}

// BindQQGroup handles POST /api/v1/admin/qqbot/chat-group/bind.
func (h *UserHandler) BindQQGroup(c *gin.Context) {
	var req BindQQGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请提供 QQ 邮箱、群标识和成员标识")
		return
	}
	user, err := h.userService.BindQQGroup(service.WithGameplayActor(c.Request.Context(), getAdminIDFromContext(c)), req.QQEmail, req.GroupID, req.MemberID, req.QQNickname)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"user_id": user.ID, "qq_email": user.Email, "chat_group_user_id": user.ChatGroupUserID,
		"chat_group_joined_at": user.ChatGroupJoinedAt, "chat_group_bound_at": user.ChatGroupBoundAt,
	})
}

type BindQQGroupByCodeRequest struct {
	BindingCode string `json:"binding_code" binding:"required,max=64"`
	MemberID    string `json:"member_id" binding:"required,max=255"`
	QQNickname  string `json:"qq_nickname" binding:"omitempty,max=255"`
}

func (h *UserHandler) BindQQGroupByCode(c *gin.Context) {
	var req BindQQGroupByCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请提供绑定码和成员标识")
		return
	}
	user, err := h.userService.BindQQGroupByCode(service.WithGameplayActor(c.Request.Context(), getAdminIDFromContext(c)), req.BindingCode, req.MemberID, req.QQNickname)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"user_id": user.ID, "chat_group_user_id": user.ChatGroupUserID, "chat_group_joined_at": user.ChatGroupJoinedAt, "chat_group_bound_at": user.ChatGroupBoundAt, "chat_group_left_at": user.ChatGroupLeftAt})
}

func (h *UserHandler) LeaveQQGroup(c *gin.Context) {
	var req struct {
		MemberID string `json:"member_id" binding:"required,max=255"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请提供成员标识")
		return
	}
	user, err := h.userService.LeaveQQGroup(service.WithGameplayActor(c.Request.Context(), getAdminIDFromContext(c)), req.MemberID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"user_id": user.ID, "chat_group_user_id": user.ChatGroupUserID, "chat_group_left_at": user.ChatGroupLeftAt})
}
