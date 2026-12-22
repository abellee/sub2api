package service

import "github.com/tidwall/gjson"

// RequestedImageCount reads output units, never the number of reference images.
func RequestedImageCount(body []byte) int {
	for _, path := range []string{"n", "generationConfig.candidateCount", "generation_config.candidate_count"} {
		if n := gjson.GetBytes(body, path).Int(); n > 0 {
			return int(n)
		}
	}
	return 1
}

func requestedImagesForOutput(body []byte, returned int) int {
	if returned == 0 {
		return 0
	}
	return RequestedImageCount(body)
}

// Only the customer charge is capped. TotalCost, account quota and account
// statistics still cover every output. Apply before adding any search fee.
func capImageCharge(cost *CostBreakdown, requested, returned int) *CostBreakdown {
	if requested > 0 && returned > requested && cost != nil && cost.BillingMode != string(BillingModeToken) {
		cost.ActualCost = cost.ActualCost / float64(returned) * float64(requested)
	}
	return cost
}

// resolveBillableImageCount 读取返回张数，无法解析时沿用各端点的兜底规则。
//
// 官方多图响应没有 n 字段，只以响应体 data/output 中实际返回的图片为准。
// 解析不到张数时：
//   - 分组开启按张计费：按 1 张兜底，避免已成功出图的请求完全漏计；
//   - 未开启：保持原口径（流式 0 张、非流式回退请求 n），不能因为开关之外的原因多扣。
func resolveBillableImageCount(reported, requested int, fallbackToOne bool) int {
	if reported > 0 {
		return reported
	}
	if fallbackToOne {
		return 1
	}
	if requested > 0 {
		return requested
	}
	return 0
}
