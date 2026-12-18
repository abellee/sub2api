package handler

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const creativeUploadDisabled = "自动上传未开启，暂时无法上传你的图片或文件。请先自行上传到无需登录即可下载的位置。上传完成后，把 HTTPS 链接粘贴到浏览器地址栏，确认能直接打开图片或下载文件，再把链接发给我。"

// Resolve tier aliases before selecting a group. Gemini takes a tier and ratio, not pixels.
func normalizeCreativeImageSize(a *creation.Input) error {
	if a.Size == "8k" {
		a.Size = "8K"
	}
	if a.Size != "auto" && !strings.Contains(a.Size, "x") {
		return nil
	}
	if a.Ratio != "" {
		return creativeIssue("精确尺寸或 auto 不能同时指定画幅")
	}
	switch {
	case a.Size == "auto":
		a.Dimensions, a.Size = a.Size, ""
	case a.Model == creation.NanoBanana3 && a.Size == "7680x4320":
		a.Size, a.Ratio = "8K", "16:9"
	case a.Model == creation.NanoBanana3 && a.Size == "4320x7680":
		a.Size, a.Ratio = "8K", "9:16"
	default:
		if _, _, ok := creation.Dimensions(a.Size); !ok {
			return creativeIssue("尺寸请填写宽x高，例如 1920x1080")
		}
		a.Dimensions, a.Size = a.Size, service.NormalizeImageBillingTierOrDefault(a.Size)
	}
	return nil
}

// GPT Image uses pixel dimensions for both generation and edits. Keep the
// requested tier on the job and translate only the selected model's payload.
var creativeGPTSizes = map[string][3]string{
	"1:1":  {"1024x1024", "2048x2048", "2880x2880"},
	"3:2":  {"1536x1024", "2160x1440", "3456x2304"},
	"2:3":  {"1024x1536", "1440x2160", "2304x3456"},
	"16:9": {"1280x720", "2560x1440", "3840x2160"},
	"9:16": {"720x1280", "1440x2560", "2160x3840"},
	"4:3":  {"1024x768", "2048x1536", "3200x2400"},
	"3:4":  {"768x1024", "1536x2048", "2400x3200"},
	"21:9": {"1280x544", "2560x1088", "3840x1600"},
}

// The Adobe table differs from the GPT examples even for identically named models.
func creativeSize(a creation.Input, family string) string {
	if a.Dimensions != "" {
		return a.Dimensions
	}
	if family != "gpt" && family != "adobe" && family != "muse-image" {
		return a.Size
	}
	ratio := a.Ratio
	if ratio == "" {
		ratio = "1:1"
	}
	tier := map[string]int{"1K": 0, "2K": 1, "4K": 2}[a.Size]
	if family == "gpt" {
		if size := map[string]string{"1K16:9": "1792x1008", "1K9:16": "1008x1792", "2K3:2": "2304x1536", "2K2:3": "1536x2304"}[a.Size+ratio]; size != "" {
			return size
		}
	}
	if family == "muse-image" || creativeGPTSizes[ratio][tier] == "" {
		var w, h int
		fmt.Sscanf(ratio, "%d:%d", &w, &h)
		if min(w, h) <= 0 {
			return ""
		}
		edge := []int{1024, 2048, 4096}[tier]
		if family == "muse-image" && tier == 2 && max(w, h) == 16 && min(w, h) == 9 {
			edge = 3840
		}
		pixels := func(n int) int { return max(64, ((n*edge/max(w, h)+8)/16)*16) }
		return fmt.Sprintf("%dx%d", pixels(w), pixels(h))
	}
	return creativeGPTSizes[ratio][tier]
}
func creativePayload(platform, k string, a creation.Input, assets creativeAssets, l creation.Limits) (string, []byte) {
	path := "/v1/images/generations/async"
	fields := gin.H{"model": a.Model, "prompt": a.Prompt}
	set := func(k, v string) {
		if v != "" {
			fields[k] = v
		}
	}
	imageObjects := func() []gin.H {
		images := make([]gin.H, 0, len(a.References))
		for _, id := range a.References {
			images = append(images, gin.H{"image_url": assets[id].link})
		}
		return images
	}
	switch {
	case creation.IsVideo(k):
		path = "/v1/videos/generations"
		set("aspect_ratio", a.Ratio)
		fields["duration"] = a.Duration
		fields["resolution"] = a.Resolution
		if l.Family == "legacy" {
			if len(a.References) == 1 {
				fields["image"] = gin.H{"url": assets[a.References[0]].link}
			} else if len(a.References) > 1 {
				fields["images"] = imageObjects()
			}
		} else {
			prefix := ""
			if l.Family == "factory" {
				prefix = "reference_"
				if a.First != "" {
					fields["input_reference"] = assets[a.First].link
				}
				if a.Last != "" {
					fields["last_frame"] = assets[a.Last].link
				}
			}
			for name, items := range map[string][]string{"images": a.References, "videos": a.Videos, "audios": a.Audios} {
				if len(items) > 0 {
					fields[prefix+name] = assets.links(items)
				}
			}
		}
	case platform == service.PlatformGemini:
		path = "/v1beta/models/" + a.Model + ":generateContent?async=true"
		parts := []gin.H{{"text": a.Prompt}}
		for _, id := range a.References {
			src := assets[id]
			parts = append(parts, gin.H{"fileData": gin.H{"mimeType": src.mime, "fileUri": src.link}})
		}
		settings := gin.H{"imageSize": a.Size}
		if a.Ratio != "" {
			settings["aspectRatio"] = a.Ratio
		}
		modes := []string{"IMAGE"}
		if a.IncludeText {
			modes = []string{"TEXT", "IMAGE"}
		}
		fields = gin.H{"contents": []gin.H{{"role": "user", "parts": parts}}, "generationConfig": gin.H{"imageConfig": settings, "responseModalities": modes, "candidateCount": a.Count}}
	default:
		if a.Format != "gif" {
			fields["size"] = creativeSize(a, l.Family)
		}
		if !service.IsGPTImageGenerationModel(a.Model) {
			set("aspect_ratio", a.Ratio)
		}
		set("quality", a.Quality)
		set("output_format", a.Format)
		set("background", a.Background)
		for name, v := range map[string]*int{"frame_count": a.Frames, "frame_duration_ms": a.FrameMS, "output_compression": a.Compression} {
			if v != nil {
				fields[name] = *v
			}
		}
		fields["n"] = a.Count
		fields["response_format"] = "url"
		if k == creation.Edit {
			path = "/v1/images/edits/async"
			if l.Family == "muse-image" {
				fields["images"] = assets.links(a.References)
			} else {
				fields["images"] = imageObjects()
			}
			if a.Mask != "" {
				fields["mask"] = gin.H{"image_url": assets[a.Mask].link}
			}
		}
	}
	raw, _ := json.Marshal(fields)
	return path, raw
}
