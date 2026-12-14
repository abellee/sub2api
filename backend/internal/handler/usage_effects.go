package handler

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *UsageHandler) RecordEffect(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(token)) != 1 {
			response.Unauthorized(c, "Invalid internal token")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024))
		decoder.DisallowUnknownFields()
		var receipt service.UsageEffectWrite
		if err := decoder.Decode(&receipt); err != nil || decoder.Decode(new(any)) != io.EOF {
			response.BadRequest(c, "Invalid usage effect receipt")
			return
		}
		if err := h.usageService.RecordEffect(c.Request.Context(), &receipt); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, gin.H{"recorded": true})
	}
}

func (h *UsageHandler) ApplyUsageCredit(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(token)) != 1 {
			response.Unauthorized(c, "Invalid internal token")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024))
		decoder.DisallowUnknownFields()
		var request service.UsageCreditRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			response.BadRequest(c, "Invalid usage credit")
			return
		}
		if err := h.usageService.ApplyUsageCredit(c.Request.Context(), &request); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, gin.H{"applied": true})
	}
}

func (h *UsageHandler) ApplyItemBalance(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(token)) != 1 {
			response.Unauthorized(c, "Invalid internal token")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024))
		decoder.DisallowUnknownFields()
		var request service.ItemBalanceRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			response.BadRequest(c, "Invalid item balance")
			return
		}
		if err := h.usageService.ApplyItemBalance(c.Request.Context(), &request); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, gin.H{"applied": true})
	}
}

func (h *UsageHandler) EmberPool(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	balance, err := h.usageService.EmberPoolBalance(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"balance": balance})
}

func (h *UsageHandler) ApplyEmberPayout(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(token)) != 1 {
			response.Unauthorized(c, "Invalid internal token")
			return
		}
		var request service.EmberPayout
		if err := c.ShouldBindJSON(&request); err != nil {
			response.BadRequest(c, "Invalid ember payout")
			return
		}
		if err := h.usageService.ApplyEmberPayout(c.Request.Context(), request); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, gin.H{"applied": true})
	}
}
