package admin

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// 只裁剪发给开发人员的汇总结果，保留共享缓存和用户扣费。明细单独使用 DTO。
func usageSummarySuccess(c *gin.Context, data any) {
	if !middleware.IsDeveloper(c) {
		response.Success(c, data)
		return
	}
	developerUsageSummary(c, data)
}

func developerUsageSummary(c *gin.Context, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		response.InternalError(c, "Failed to encode usage summary")
		return
	}
	var summary any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&summary); err != nil {
		response.InternalError(c, "Failed to decode usage summary")
		return
	}
	omitAccountCosts(summary)
	response.Success(c, summary)
}

func omitAccountCosts(value any) {
	switch v := value.(type) {
	case map[string]any:
		delete(v, "account_cost")
		delete(v, "total_account_cost")
		delete(v, "today_account_cost")
		for _, child := range v {
			omitAccountCosts(child)
		}
	case []any:
		for _, child := range v {
			omitAccountCosts(child)
		}
	}
}

func settingsSuccess(c *gin.Context, data map[string]any) {
	if middleware.IsDeveloper(c) {
		for key := range data {
			if strings.HasPrefix(key, "payment_") {
				delete(data, key)
			}
		}
	}
	response.Success(c, data)
}
