package creation

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const NanoBanana3 = "gemini-nano-banana-3"

// Limits is shared by discovery, routing and validation of each actual model.
type Limits struct {
	Family      string   `json:"family"`
	Specs       []string `json:"specs"`
	Ratios      []string `json:"aspect_ratios,omitempty"`
	Min         int      `json:"min_seconds,omitempty"`
	Max         int      `json:"max_seconds,omitempty"`
	Images      int      `json:"max_images"`
	Videos      int      `json:"max_videos,omitempty"`
	Audios      int      `json:"max_audios,omitempty"`
	Total       int      `json:"max_assets,omitempty"`
	ImageMiB    int      `json:"image_mib"`
	VideoMiB    int      `json:"video_mib,omitempty"`
	AudioMiB    int      `json:"audio_mib,omitempty"`
	TotalMiB    int      `json:"total_mib,omitempty"`
	First       bool     `json:"first_frame,omitempty"`
	Pair        bool     `json:"first_last_frames,omitempty"`
	Count       int      `json:"max_count,omitempty"`
	Formats     []string `json:"output_formats,omitempty"`
	Quality     []string `json:"quality,omitempty"`
	Mask        bool     `json:"mask,omitempty"`
	Background  bool     `json:"background,omitempty"`
	Compression bool     `json:"output_compression,omitempty"`
	Pixels      bool     `json:"pixel_size,omitempty"`
	AutoSize    bool     `json:"auto_size,omitempty"`
	Text        bool     `json:"include_text,omitempty"`
	GIFInput    bool     `json:"gif_input,omitempty"`
	Note        string   `json:"note,omitempty"`
}

var nativeResolution = regexp.MustCompile("-(480p|720p|1080p|768p|4k)(-|$)")

func Profile(model string, video, adobe bool) Limits {
	m := strings.ToLower(model)
	if video {
		return videoProfile(m)
	}
	l := Limits{Family: "image", Specs: []string{"1K", "2K", "4K"}, Count: 10, Images: 4, ImageMiB: 10, TotalMiB: 20}
	switch {
	case strings.HasPrefix(m, "gpt-image-"):
		l.Family = "gpt"
		l.Images = 16
		l.ImageMiB = 20
		l.TotalMiB = 0
		l.Pixels = true
		l.Mask = true
		l.Formats = []string{"png", "jpeg", "webp"}
		l.Quality = []string{"auto", "low", "medium", "high"}
		if adobe || strings.HasPrefix(m, "gpt-image-2.") {
			l.Quality = append(l.Quality, "xhigh", "max")
		}
		if adobe {
			l.Family = "adobe"
			l.Count = 4
			l.TotalMiB = 64
			l.Background = m == "gpt-image-2.5-flare" || m == "gpt-image-2.5-sunburst"
			l.Ratios = strings.Fields("1:1 3:2 2:3 16:9 9:16 4:3 3:4 21:9")
		} else {
			l.Compression = true
			l.AutoSize = true
			l.GIFInput = true
			l.Formats = append(l.Formats, "svg")
			if strings.HasPrefix(m, "gpt-image-2.6") {
				l.Formats = append(l.Formats, "gif")
			}
		}
	case strings.HasPrefix(m, "gemini-") || strings.Contains(m, "nano-banana"):
		l.Family = "gemini"
		l.Count = 4
		l.Images = 14
		l.Text = true
		l.TotalMiB = 94
		l.Ratios = strings.Fields("1:1 2:3 3:2 3:4 4:3 4:5 5:4 9:16 16:9 21:9")
		if strings.TrimSuffix(m, "-preview") == "gemini-3.1-flash-image" {
			l.Ratios = append(l.Ratios, "1:4", "4:1", "1:8", "8:1")
		}
		if m == NanoBanana3 {
			l.Specs = append(l.Specs, "8K")
			l.Note = "8K 按上游档位生成，7680x4320 和 4320x7680 分别对应 16:9 和 9:16，实际像素以上游输出为准"
		}
		if m == "gemini-2.5-flash-image" || m == "gemini-3.1-flash-lite-image" {
			l.Specs = []string{"1K"}
		}
		if m == "gemini-2.5-flash-image" {
			l.Images = 3
		}
	case strings.HasPrefix(m, "muse-image"):
		l.Family = "muse-image"
		l.Images = 20
		l.ImageMiB = 40
		l.TotalMiB = 100
		l.Count = 1
		l.Pixels = true
		l.Formats = []string{"png", "jpeg", "webp"}
	}
	return l
}
func videoProfile(m string) Limits {
	l := Limits{Family: "legacy", Min: 1, Max: 15, Images: 4, ImageMiB: 10, TotalMiB: 20, Specs: []string{"480p", "720p", "1080p"}}
	common := "16:9 9:16 1:1 4:3 3:4 21:9"
	switch {
	case m == "muse-video" || m == "muse-video-2.0":
		l.Family = "factory"
		l.Specs = []string{"720p"}
		l.First = true
		l.Max = 60
		l.Images = 30
		l.Videos = 30
		l.Audios = 30
		l.Total = 30
		l.ImageMiB = 40
		l.VideoMiB = 40
		l.AudioMiB = 40
		l.TotalMiB = 100
		l.Ratios = strings.Fields(common + " 3:2 2:3 4:5 5:4 16:10 1:2 9:21")
		l.Note = "参考视频最长 120 秒。首帧可与其他参考素材同时使用，不能指定尾帧。"
	case m == "omni-1.2-flash":
		l.Family = "factory"
		l.Specs = []string{"720p"}
		l.Min = 3
		l.Images = 3
		l.Ratios = []string{"16:9", "9:16"}
		l.Note = "11–15 秒仅支持 9:16"
	case m == "seedance-2.5":
		l.Family = "factory"
		l.Specs = []string{"480p", "720p"}
		l.Min = 4
		l.Max = 30
		l.Images = 30
		l.Audios = 10
		l.Videos = 10
		l.TotalMiB = 0
		l.Pair = true
		l.Ratios = strings.Fields(common + " auto")
		l.Note = "首帧和尾帧必须成对传入，不能与普通素材混用。"
	case strings.HasPrefix(m, "seedance"):
		l.Family = "seedance"
		l.Min = 4
		l.Max = 30
		l.Images = 30
		l.Videos = 10
		l.Audios = 10
		l.TotalMiB = 0
		if strings.Contains(m, "2.0-") {
			l.Max = 15
			l.Images = 9
			l.Videos = 3
			l.Audios = 3
			l.Total = 12
		} else if strings.Contains(m, "-flash-") {
			l.Images = 10
			l.Videos = 5
			l.Audios = 5
		}
		if strings.HasSuffix(m, "-jm") {
			l.Note = "音视频每段至少 2 秒，每类总计最多 30 秒"
		}
		if (strings.HasSuffix(m, "-jm") || strings.HasSuffix(m, "-q1")) && (strings.Contains(m, "-1080p-") || strings.Contains(m, "-4k-")) {
			l.Videos = 0
		}
	case strings.HasPrefix(m, "h3-"):
		l.Family = "h3"
		l.Specs = []string{"768p"}
		l.Min = 2
		l.Images = 9
		l.Videos = 1
		l.Audios = 2
		l.ImageMiB = 5
		l.VideoMiB = 200
		l.AudioMiB = 50
		l.TotalMiB = 0
		l.Ratios = strings.Fields(common + " 2:3 3:2")
		l.Note = "视频使用 MP4，音频使用 MP3 或 WAV"
	case strings.HasPrefix(m, "happywan-"):
		l.Family = "happywan"
		l.Min = 2
		l.Max = 45
		l.Images = 50
		l.Videos = 10
		l.Audios = 10
		l.TotalMiB = 0
		l.Ratios = strings.Fields(common)
		if strings.HasSuffix(m, "-jw") {
			l.Min = 4
			l.Ratios = append(l.Ratios, "auto")
			l.Note = "使用音频时需要同时提供图片或视频"
		}
	default:
		return l
	}
	if l.Videos > 0 && l.VideoMiB == 0 {
		l.VideoMiB = 200
	}
	if l.Audios > 0 && l.AudioMiB == 0 {
		l.AudioMiB = 50
	}
	if match := nativeResolution.FindStringSubmatch(m); match != nil {
		l.Specs = []string{match[1]}
	}
	return l
}

func (a Input) HasVideoAssets() bool {
	return len(a.References)+len(a.Videos)+len(a.Audios) > 0 || a.First != "" || a.Last != ""
}
func (l Limits) Check(a Input) error {
	if !slices.Contains(l.Specs, a.Spec()) {
		return fmt.Errorf("%s 可选规格为 %s", a.Model, strings.Join(l.Specs, "、"))
	}
	if a.Ratio != "" && (len(l.Ratios) > 0 && !slices.Contains(l.Ratios, a.Ratio) || a.Ratio == "auto" && len(l.Ratios) == 0) {
		return fmt.Errorf("%s 不支持比例 %s", a.Model, a.Ratio)
	}
	n := len(a.References)
	v := len(a.Videos)
	u := len(a.Audios)
	if n > l.Images || v > l.Videos || u > l.Audios {
		return fmt.Errorf("%s 最多支持 %d 张参考图、%d 段视频、%d 段音频", a.Model, l.Images, l.Videos, l.Audios)
	}
	if l.Max > 0 {
		if a.First != "" {
			n++
		}
		if a.Last != "" && !l.Pair {
			return errors.New("该型号不支持指定首尾帧。造片工厂的 seedance-2.5 支持该功能，请选择已开放该型号的分组")
		}
		if a.First != "" && a.Last == "" && !l.First {
			return errors.New("该型号不能单独指定首帧。请使用 Muse 或提供该型号支持的成对首尾帧")
		}
		if l.Total > 0 && n+v+u > l.Total {
			return fmt.Errorf("素材合计不能超过 %d 个", l.Total)
		}
		if a.Duration < l.Min || a.Duration > l.Max {
			return fmt.Errorf("%s 时长范围是 %d–%d 秒", a.Model, l.Min, l.Max)
		}
		if a.Model == "omni-1.2-flash" && a.Duration > 10 && a.Ratio != "9:16" {
			return errors.New(l.Note)
		}
		if l.Family == "happywan" && strings.HasSuffix(a.Model, "-jw") && u > 0 && n+v == 0 {
			return errors.New(l.Note)
		}
		return nil
	}
	if l.Family == "adobe" && len(a.Prompt) > 32768 {
		return errors.New("Adobe 提示词最多 32768 字节")
	}
	if a.Count < 1 || a.Count > l.Count {
		return fmt.Errorf("%s 每次可生成 1–%d 张", a.Model, l.Count)
	}
	if a.Mask != "" && !l.Mask {
		return errors.New("此模型不支持蒙版编辑")
	}
	if a.IncludeText && !l.Text {
		return errors.New("仅 Gemini 支持同时返回图片和文字")
	}
	if a.Quality != "" && !slices.Contains(l.Quality, a.Quality) {
		return errors.New("该型号不支持此画质")
	}
	if a.Background != "" && (!l.Background || !slices.Contains([]string{"auto", "opaque", "transparent"}, a.Background)) {
		return errors.New("该型号不支持此背景选项")
	}
	if a.Format != "" && !slices.Contains(l.Formats, a.Format) {
		return errors.New("该型号不支持指定的文件格式")
	}
	if a.Compression != nil && (!l.Compression || *a.Compression < 0 || *a.Compression > 100 || a.Format != "jpeg" && a.Format != "webp") {
		return errors.New("压缩率仅适用于支持 JPEG 或 WebP 压缩的型号，范围 0–100")
	}
	if a.Dimensions == "auto" && !l.AutoSize {
		return errors.New("此模型不支持自动尺寸")
	}
	if a.Dimensions != "" && a.Dimensions != "auto" {
		w, h, ok := Dimensions(a.Dimensions)
		if !l.Pixels || !ok || w*h > 16777216 {
			return errors.New("此模型不支持指定的像素尺寸")
		}
		switch l.Family {
		case "adobe":
			if w%16 != 0 || h%16 != 0 || max(w, h) > 3840 || max(w, h) > 3*min(w, h) || w*h < 655360 || w*h > 8294400 {
				return errors.New("Adobe 宽高须为 16 的倍数，长边不超过 3840，比例不超过 3:1，总像素 655360–8294400")
			}
		case "muse-image":
			if min(w, h) < 64 {
				return errors.New("Muse 单边至少 64 像素")
			}
		default:
			if max(w, h) > 4096 {
				return errors.New("GPT 单边不能超过 4096 像素")
			}
		}
	}
	return nil
}
func Dimensions(s string) (int, int, bool) {
	x, y, ok := strings.Cut(s, "x")
	if !ok || len(x) > 4 || len(y) > 4 {
		return 0, 0, false
	}
	w, e := strconv.Atoi(x)
	h, f := strconv.Atoi(y)
	return w, h, e == nil && f == nil && min(w, h) > 0 && max(w, h) <= 8192
}

// The client normally assigns the frame fields. Accept simple numbered directives
// from older clients too, but never guess by attachment order alone.
var frameDirective = regexp.MustCompile(`(?:^|[，,。、；;\n])\s*(?:用|将|把)?\s*(?:第\s*([12一二])\s*张(?:图(?:片)?)?|图(?:片)?\s*([12一二]))\s*(?:作为?|用作|设为|当作|当|做|为|是)?\s*(?:视频的?)?\s*(首帧|第一帧|开场|开头|尾帧|末帧|最后一帧|结尾|结束画面)`)
var namedEndFrame = regexp.MustCompile(`(?i)首尾帧|尾帧|末帧|最后一帧|\b(last|end|closing)[ -]frame\b`)
var namedStartFrame = regexp.MustCompile(`(?i)首帧|第一帧|\b(first|start|opening)[ -]frame\b`)

func (a *Input) ResolveFrameRoles() error {
	if a.Last != "" || len(a.References) == 0 {
		return nil
	}
	if a.First != "" {
		if namedEndFrame.MatchString(a.Prompt) {
			return errors.New("提示词提到了尾帧，请将结尾图片放入 last_frame，并移除普通参考素材")
		}
		return nil
	}
	matches := frameDirective.FindAllStringSubmatch(a.Prompt, 3)
	if len(matches) == 0 && !namedStartFrame.MatchString(a.Prompt) && !namedEndFrame.MatchString(a.Prompt) {
		return nil
	}
	if len(matches) == len(a.References) && len(matches) <= 2 {
		start, end := -1, -1
		for _, m := range matches {
			i := 0
			if n := m[1] + m[2]; n == "二" || n == "2" {
				i = 1
			}
			switch m[3] {
			case "首帧", "第一帧", "开场", "开头":
				start = i
			default:
				end = i
			}
		}
		if len(matches) == 2 && start >= 0 && end >= 0 && start != end {
			a.First, a.Last, a.References = a.References[start], a.References[end], nil
			return nil
		}
		if len(matches) == 1 && start == 0 && !namedEndFrame.MatchString(a.Prompt) {
			a.First, a.References = a.References[0], nil
			return nil
		}
	}
	return errors.New("提示词提到指定帧，请按用户指定的图片填写 first_frame 和 last_frame。用途不明确时请先确认，普通参考图请只保留画面描述")
}
