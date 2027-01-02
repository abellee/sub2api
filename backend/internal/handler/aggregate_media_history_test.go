package handler

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAggregateMediaTerminalOutcome(t *testing.T) {
	req := mediahub.SettleRequest{Status: "succeeded", Duration: 90 * time.Second,
		Usage:      &mediahub.Usage{Unit: mediahub.UnitImage, Quantity: 1},
		Parameters: map[string]any{"n": "2", "size": "2048x2048"}}
	require.Equal(t, service.MediaOutcome{Success: true, Spec: service.ImageGenerationSpec("2K", 2), Millis: 90000}, mediaHubOutcome(req))
	req.Usage = &mediahub.Usage{Unit: mediahub.UnitSecond, Quantity: 12}
	req.Parameters = map[string]any{"resolution": "720p", "duration": 8.0}
	require.Equal(t, service.VideoGenerationSpec("720p", 8), mediaHubOutcome(req).Spec)
	req.Status = "failed"
	req.Usage = nil
	require.False(t, mediaHubOutcome(req).Success)
}
