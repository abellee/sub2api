package handler

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
)

type mediaResultSinkFunc func(mediahub.SettleRequest) error

func (f mediaResultSinkFunc) Settle(req mediahub.SettleRequest) error { return f(req) }

func TestMediaHubVideoUsesMainSiteVideoFields(t *testing.T) {
	req := mediahub.SettleRequest{RequestID: "media_task_settle:mtask_1", Model: "grok-imagine-video-1.5", Duration: 12750 * time.Millisecond, Usage: &mediahub.Usage{Unit: mediahub.UnitSecond, Quantity: 10}, Parameters: map[string]any{"resolution": "720p"}}
	r, err := mediaHubUsageResult(req)
	if err != nil {
		t.Fatal(err)
	}
	if r.Duration != req.Duration {
		t.Fatalf("generation duration lost: %v", r.Duration)
	}
	if r.VideoCount != 1 || r.VideoDurationSeconds != 10 || r.VideoResolution != "720p" || r.ImageCount != 0 || r.RequestID != req.RequestID {
		t.Fatalf("video billing mapping=%+v", r)
	}
	for _, seconds := range []int{20, 30, 60, 120} {
		req.Usage.Quantity = float64(seconds)
		r, err = mediaHubUsageResult(req)
		if err != nil || r.VideoDurationSeconds != seconds {
			t.Fatalf("actual video duration %d was rejected or truncated: %+v %v", seconds, r, err)
		}
	}
	req.Usage = &mediahub.Usage{Unit: mediahub.UnitImage, Quantity: 3}
	r, err = mediaHubUsageResult(req)
	if err != nil || r.ImageCount != 3 || !r.ImageEndpoint || r.VideoCount != 0 {
		t.Fatalf("image billing mapping=%+v %v", r, err)
	}
}

func TestMediaHubHappyWanBillingSeconds(t *testing.T) {
	var usage mediahub.Usage
	if err := json.Unmarshal([]byte(`{"quantity":4,"unit":"second","video_total_seconds":8.01}`), &usage); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		model       string
		total, want float64
	}{
		{"happywan-480p", usage.VideoTotalSeconds, 8.01},
		{"jm-happywan-720p", 9.319002, 9.319002},
		{"happywan-1080p", 0, 4},
		{"happywan-480p", -1, 4},
		{"happywan-480p", math.Inf(1), 4},
		{"other-video", 8.01, 0},
	} {
		usage.VideoTotalSeconds = tc.total
		r, err := mediaHubUsageResult(mediahub.SettleRequest{Model: tc.model, Usage: &usage})
		if err != nil || r.VideoDurationSeconds != 4 || r.VideoBillingSeconds != tc.want {
			t.Fatalf("model=%s total=%v result=%+v err=%v", tc.model, tc.total, r, err)
		}
	}
}

func TestMediaHubManualVideoUsesTotalSeconds(t *testing.T) {
	req := mediahub.SettleRequest{Manual: true, Model: "video-720p-test", Usage: &mediahub.Usage{Unit: mediahub.UnitSecond, Quantity: 13}, Parameters: map[string]any{"duration": "5"}, Result: map[string]any{"duration": 5}}
	r, err := mediaHubUsageResult(req)
	if err != nil || r.VideoDurationSeconds != 13 || r.VideoResolution != "720p" {
		t.Fatalf("manual usage %+v %v", r, err)
	}
	req.Result["resolution"] = "1080p"
	r, err = mediaHubUsageResult(req)
	if err != nil || r.VideoResolution != "1080p" {
		t.Fatal(r, err)
	}
}

func TestMediaHubVideoRejectsInvalidUsage(t *testing.T) {
	for _, quantity := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1), float64(math.MaxInt32) + 1} {
		_, err := mediaHubUsageResult(mediahub.SettleRequest{Usage: &mediahub.Usage{Unit: mediahub.UnitSecond, Quantity: quantity}})
		if err == nil {
			t.Fatalf("invalid duration accepted: %v", quantity)
		}
	}
}

func TestMediaUsageEndpoint(t *testing.T) {
	const fallback = "/v1/images/generations"
	for _, path := range []string{"", "https://provider.test/private", "//provider.test/path", "/path?key=test"} {
		if got := mediaUsageEndpoint(path, fallback); got != fallback {
			t.Fatal(got)
		}
	}
	if got := mediaUsageEndpoint("/v1/images/edits", fallback); got != "/v1/images/edits" {
		t.Fatal(got)
	}
}
