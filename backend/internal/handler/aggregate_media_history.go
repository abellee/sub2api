package handler

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func mediaHubOutcome(req mediahub.SettleRequest) service.MediaOutcome {
	sample := service.MediaOutcome{Success: req.Status == "succeeded", Millis: req.Duration.Milliseconds()}
	if !sample.Success || req.Usage == nil {
		return sample
	}
	resolution, _ := req.Parameters["resolution"].(string)
	switch req.Usage.Unit {
	case mediahub.UnitSecond:
		seconds, _ := strconv.ParseFloat(fmt.Sprint(req.Parameters["duration"]), 64)
		if seconds <= 0 {
			seconds = req.Usage.Quantity
		}
		sample.Spec = service.VideoGenerationSpec(resolution, int(math.Ceil(seconds)))
	case mediahub.UnitImage:
		n, _ := strconv.Atoi(fmt.Sprint(req.Parameters["n"]))
		size, _ := req.Parameters["size"].(string)
		sample.Spec = service.ImageGenerationSpec(firstNonEmptyString(size, resolution), n)
	}
	return sample
}

// Keep only the last native attempt. An account retry within this group is
// not a second generation, and accepting an async job is not success.
type mediaGenerationObservation struct {
	started           time.Time
	failed, generated bool
}

func (o *mediaGenerationObservation) finish(c *gin.Context, keys *service.APIKeyService, key *service.APIKey, model string, spec service.MediaGenerationSpec) {
	status := c.Writer.Status()
	clientError := status >= 400 && status < 500 && status != http.StatusTooManyRequests
	if !o.generated && (!o.failed || c.Request.Context().Err() != nil || clientError) {
		return
	}
	if key.GroupID != nil {
		keys.RecordMediaOutcome(c.Request.Context(), *key.GroupID, model, uuid.NewString(), service.MediaOutcome{
			Success: o.generated, Spec: spec, Millis: time.Since(o.started).Milliseconds(),
		})
	}
}

func (h *OpenAIGatewayHandler) observeVideoTask(ctx context.Context, key *service.APIKey, taskID string, pending *service.GrokVideoPendingBilling, success bool) {
	if pending == nil || key.GroupID == nil {
		return
	}
	spec := service.VideoGenerationSpec(pending.VideoResolution, pending.VideoDurationSeconds)
	h.apiKeyService.RecordMediaOutcome(ctx, *key.GroupID, firstNonEmptyString(pending.OriginalModel, pending.Model), service.StableGrokVideoBillingRequestID(taskID), service.MediaOutcome{
		Spec: spec, Success: success, Millis: service.GrokVideoE2EDuration(pending.CreatedAt, time.Now()).Milliseconds(),
	})
}
