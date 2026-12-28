package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// 分组、使用记录和诊断页面只需要选择账号，不返回账号配置、凭证或计费倍率。
type accountOption struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	Schedulable bool   `json:"schedulable"`
}

func optionForAccount(account *service.Account) accountOption {
	return accountOption{ID: account.ID, Name: account.Name, Platform: account.Platform, Type: account.Type, Status: account.Status, Schedulable: account.Schedulable}
}

func (h *AccountHandler) ListOptions(c *gin.Context) {
	page, size := response.ParsePagination(c)
	group, err := strconv.ParseInt(c.DefaultQuery("group", "0"), 10, 64)
	if err != nil || group < 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	items, total, err := h.adminService.ListAccounts(c.Request.Context(), page, size, c.Query("platform"), c.Query("type"), c.Query("status"), strings.TrimSpace(c.Query("search")), group, "", "id", "asc", "")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	out := make([]accountOption, len(items))
	for i := range items {
		out[i] = optionForAccount(&items[i])
	}
	response.Paginated(c, out, total, page, size)
}

func (h *AccountHandler) GetOption(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	account, err := h.adminService.GetAccount(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, optionForAccount(account))
}
