package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// POST /v1/recharge/usdt. Only the amount is caller-controlled.
func (h *PaymentHandler) CreateUSDTRecharge(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req struct {
		Amount float64 `json:"amount" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Provide a numeric amount in CNY")
		return
	}

	result, err := h.paymentService.CreateUSDTRecharge(c.Request.Context(), subject.UserID, req.Amount,
		c.GetHeader("Idempotency-Key"), c.ClientIP(), c.Request.Host)
	if err != nil {
		if after := service.RetryAfterSecondsFromError(err); after > 0 {
			c.Header("Retry-After", strconv.Itoa(after))
		}
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}

// GET /v1/recharge/orders/:id
func (h *PaymentHandler) GetUSDTRecharge(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid order ID")
		return
	}
	result, err := h.paymentService.GetUSDTRecharge(c.Request.Context(), id, subject.UserID)
	if response.ErrorFrom(c, err) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}
