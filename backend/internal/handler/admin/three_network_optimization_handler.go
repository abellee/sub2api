package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type ThreeNetworkOptimizationHandler struct {
	svc *service.ThreeNetworkOptimizationService
}

func NewThreeNetworkOptimizationHandler(svc *service.ThreeNetworkOptimizationService) *ThreeNetworkOptimizationHandler {
	svc.Start()
	return &ThreeNetworkOptimizationHandler{svc: svc}
}

func (h *ThreeNetworkOptimizationHandler) Status(c *gin.Context) {
	status, err := h.svc.Status(c.Request.Context())
	if err != nil {
		response.InternalError(c, "加载三网优化状态失败")
		return
	}
	response.Success(c, status)
}

func (h *ThreeNetworkOptimizationHandler) UserStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	status, err := h.svc.EndpointStatus(c.Request.Context())
	if err != nil {
		response.InternalError(c, "加载线路状态失败")
		return
	}
	response.Success(c, status)
}

func (h *ThreeNetworkOptimizationHandler) SaveSettings(c *gin.Context) {
	var in service.ThreeNetworkSettingsUpdate
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "设置格式无效")
		return
	}
	status, err := h.svc.SaveSettings(c.Request.Context(), in)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}
