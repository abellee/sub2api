package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *PaymentHandler) GetBEpusdtCheckout(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid order ID")
		return
	}
	info, err := h.paymentService.GetBEpusdtCheckout(c.Request.Context(), id, subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, info)
}

func (h *PaymentHandler) SelectBEpusdtNetwork(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid order ID")
		return
	}
	var req struct {
		Network string `json:"network" binding:"required,max=40"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid network")
		return
	}
	info, err := h.paymentService.SelectBEpusdtNetwork(c.Request.Context(), id, subject.UserID, req.Network)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, info)
}
