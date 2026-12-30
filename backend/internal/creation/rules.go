package creation

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Image   = "image"
	Edit    = "edit"
	Video   = "video"
	Animate = "animate"
)

var Kinds = []string{Image, Edit, Video, Animate}
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var operationID = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,96}$`)
var aspect = regexp.MustCompile(`^[1-9][0-9]?:[1-9][0-9]?$`)

type Defaults struct {
	Enabled  bool   `json:"enabled"`
	Model    string `json:"model"`
	Spec     string `json:"spec"`
	Count    int    `json:"count"`
	Duration int    `json:"duration"`
	Ratio    string `json:"ratio"`
}
type Rule struct {
	Aliases      map[int64]string `json:"-"`
	Selectable   bool             `json:"selectable"`
	Enabled      bool             `json:"enabled"`
	Name         string           `json:"name"`
	Kind         string           `json:"kind"`
	Model        string           `json:"model"`
	Spec         string           `json:"spec"` // empty matches any supported resolution
	BackupModels map[int64]string `json:"backup_models,omitempty"`
	Groups       []int64          `json:"groups"`
	Failover     bool             `json:"failover"`
}
type UploadConfig struct {
	Enabled bool `json:"enabled"`
	MaxMiB  int  `json:"max_mib"`
	Minutes int  `json:"minutes"`
}

func (u UploadConfig) Validate() error {
	if u.Enabled && (u.MaxMiB < 1 || u.Minutes < 1) {
		return errors.New("单个文件上限和可引用时长都请填写正整数")
	}
	return nil
}

// Avoid wrapping a large configured limit into a small or negative byte count.
func (u UploadConfig) MaxBytes() int64 {
	if int64(u.MaxMiB) > math.MaxInt64>>20 {
		return math.MaxInt64
	}
	return int64(u.MaxMiB) << 20
}

func (u UploadConfig) ExpiresAt(start time.Time) time.Time {
	// UTC days avoid both daylight-saving changes and duration overflow.
	const day = 24 * 60
	return start.UTC().AddDate(0, 0, u.Minutes/day).Add(time.Duration(u.Minutes%day) * time.Minute)
}

type Config struct {
	ImageProfiles map[int64]string    `json:"image_profiles,omitempty"`
	Upload        UploadConfig        `json:"upload"`
	Enabled       bool                `json:"enabled"`
	Version       int64               `json:"version"`
	Defaults      map[string]Defaults `json:"defaults"`
	Rules         []Rule              `json:"rules"`
}

func Initial() Config {
	c := Config{Upload: UploadConfig{MaxMiB: 10, Minutes: 30}, Defaults: map[string]Defaults{}, Rules: []Rule{}}
	for _, k := range Kinds {
		d := Defaults{Spec: "1K", Count: 1}
		if IsVideo(k) {
			d = Defaults{Spec: "720p", Duration: 5}
		}
		c.Defaults[k] = d
	}
	return c
}
func IsVideo(k string) bool { return k == Video || k == Animate }
func validSpec(k, s string) bool {
	return slices.Contains(specsFor(k), s)
}

// ModelFor keeps overrides attached to group IDs even when candidates are skipped.
func (r Rule) ModelFor(id int64) string {
	if len(r.Groups) > 0 && id != r.Groups[0] {
		if model := r.BackupModels[id]; model != "" {
			return model
		}
	}
	return r.Model
}

type GroupCheck func(id int64, kind, model string) error

func (c Config) Validate(check GroupCheck) error {
	return c.ValidateWithProfiles(check, func(id int64, model string, video bool) Limits {
		return Profile(model, video, c.ImageProfiles[id] == "adobe")
	})
}
func (c Config) ValidateWithProfiles(check GroupCheck, limits func(int64, string, bool) Limits) error {
	for i, r := range c.Rules {
		if !r.Enabled {
			continue
		}
		if !modelName.MatchString(r.Model) || !validSpec(r.Kind, buildSpec(r.Kind, r.Spec)) || len(r.Groups) == 0 || len(r.Groups) > 16 {
			return fmt.Errorf("规则 %d：请选择有效的模型、规格和主分组", i+1)
		}
		seen := map[int64]bool{}
		for j, g := range r.Groups {
			if j > 0 && !r.Failover && !r.Selectable {
				break
			}
			if g < 1 {
				return fmt.Errorf("规则 %d：请选择第 %d 个分组", i+1, j+1)
			}
			if seen[g] {
				return fmt.Errorf("规则 %d：分组 %d 在同一条规则中重复", i+1, g)
			}
			model := r.ModelFor(g)
			if model != r.Model && !modelName.MatchString(model) {
				return fmt.Errorf("规则 %d：备用组 %d 的模型名称格式无效", i+1, g)
			}
			if err := check(g, r.Kind, model); err != nil {
				return fmt.Errorf("规则 %d：分组 %d %w", i+1, g, err)
			}
			if j == 0 && r.Spec == "8K" && !slices.Contains(limits(g, model, false).Specs, r.Spec) {
				return fmt.Errorf("规则 %d：%s 不支持 8K", i+1, model)
			}
			seen[g] = true
		}
	}
	n := 0
	for _, k := range Kinds {
		d := c.Defaults[k]
		if !d.Enabled {
			continue
		}
		n++
		if !validSpec(k, d.Spec) {
			return fmt.Errorf("%s 默认规格无效", k)
		}
		rule, in, err := c.Match(k, Input{})
		if err == nil {
			if IsVideo(k) {
				in.Resolution = d.Spec
			}
			err = limits(rule.Groups[0], in.Model, IsVideo(k)).Check(in)
		}
		if err != nil {
			return fmt.Errorf("%s 默认配置：%w", k, err)
		}
	}
	if c.Enabled && n == 0 {
		return errors.New("请至少开启一种创作功能")
	}
	return nil
}
func buildSpec(k, s string) string {
	if s != "" {
		return s
	}
	if IsVideo(k) {
		return "720p"
	}
	return "1K"
}

type Input struct {
	Metadata    bool     `json:"include_metadata,omitempty"`
	First       string   `json:"first_frame,omitempty"`
	Last        string   `json:"last_frame,omitempty"`
	Videos      []string `json:"reference_videos,omitempty"`
	Audios      []string `json:"reference_audios,omitempty"`
	Mask        string   `json:"mask,omitempty"`
	Quality     string   `json:"quality,omitempty"`
	Format      string   `json:"output_format,omitempty"`
	Background  string   `json:"background,omitempty"`
	Compression *int     `json:"output_compression,omitempty"`
	Frames      *int     `json:"frame_count,omitempty"`
	FrameMS     *int     `json:"frame_duration_ms,omitempty"`
	IncludeText bool     `json:"include_text,omitempty"`
	Dimensions  string   `json:"-"`

	UploadChallenge  string   `json:"challenge,omitempty"`
	UploadChallenges []string `json:"challenges,omitempty"`
	Group            string   `json:"group,omitempty"`
	Operation        string   `json:"operation_id,omitempty"`
	Task             string   `json:"task_id,omitempty"`
	Model            string   `json:"model,omitempty"`
	Prompt           string   `json:"prompt,omitempty"`
	References       []string `json:"references,omitempty"`
	Size             string   `json:"size,omitempty"`
	Resolution       string   `json:"resolution,omitempty"`
	Ratio            string   `json:"aspect_ratio,omitempty"`
	Count            int      `json:"count,omitempty"`
	Duration         int      `json:"duration_seconds,omitempty"`
	Limit            int      `json:"limit,omitempty"`
}

func (a Input) Kind(tool string) (string, error) {
	if !operationID.MatchString(a.Operation) || strings.TrimSpace(a.Prompt) == "" || utf8.RuneCountInString(a.Prompt) > 32000 {
		return "", errors.New("需要 8–96 位操作标识和不超过 32000 字的提示词")
	}
	if tool == "media_generate_video" {
		if a.Last != "" && (a.First == "" || len(a.References)+len(a.Videos)+len(a.Audios) > 0) {
			return "", errors.New("尾帧必须搭配首帧，不能同时传普通参考素材")
		}
		if a.Size != "" || a.Count != 0 || a.Mask != "" || a.Format != "" || a.Background != "" || a.Compression != nil || a.Quality != "" || a.IncludeText || a.Frames != nil || a.FrameMS != nil {
			return "", errors.New("视频请使用 resolution 和 duration_seconds")
		}
		if a.HasVideoAssets() {
			return Animate, nil
		}
		return Video, nil
	}
	if a.Mask != "" && len(a.References) == 0 {
		return "", errors.New("蒙版必须搭配原图")
	}
	if (a.Frames != nil || a.FrameMS != nil) && a.Format != "gif" {
		return "", errors.New("帧数和帧时长仅适用于 GIF")
	}
	if a.Frames != nil && (*a.Frames < 2 || *a.Frames > 16) || a.FrameMS != nil && (*a.FrameMS < 20 || *a.FrameMS > 655350) {
		return "", errors.New("GIF 帧数为 2–16，每帧时长为 20–655350 毫秒")
	}
	if a.Format == "gif" && (a.Size != "" || a.Ratio != "") {
		return "", errors.New("GIF 尺寸由模型决定，请省略尺寸与比例")
	}
	if a.Resolution != "" || a.Duration != 0 || len(a.Videos)+len(a.Audios) > 0 || a.First != "" || a.Last != "" {
		return "", errors.New("图片请使用 size 和 count")
	}
	if len(a.References) > 0 {
		return Edit, nil
	}
	return Image, nil
}
func (a Input) Spec() string {
	if a.Resolution != "" {
		return a.Resolution
	}
	return a.Size
}

func (c Config) resolveInput(k string, a Input) (Input, error) {
	d := c.Defaults[k]
	if !d.Enabled {
		return a, errors.New("该创作功能未开放")
	}
	if a.Model == "" {
		a.Model = d.Model
	}
	if a.Ratio == "" && a.Dimensions == "" && a.Format != "gif" {
		a.Ratio = d.Ratio
	}
	if a.Ratio != "" && a.Ratio != "auto" && !aspect.MatchString(a.Ratio) {
		return a, errors.New("比例应为 16:9 等格式")
	}
	if IsVideo(k) {
		if a.Resolution == "" {
			a.Resolution = videoSpec(a.Model, d.Spec)
		}
		if a.Duration == 0 {
			a.Duration = d.Duration
		}
		if a.Duration < 1 || a.Duration > 60 {
			return a, errors.New("时长应为 1–60 秒")
		}
	} else {
		if a.Size == "" {
			a.Size = d.Spec
		}
		if a.Count == 0 {
			a.Count = d.Count
		}
		if a.Count < 1 || a.Count > 10 {
			return a, errors.New("张数应为 1–10")
		}
	}
	if !validSpec(k, a.Spec()) {
		return a, errors.New("不支持此分辨率")
	}
	return a, nil
}

// Match deliberately works on disabled drafts too: preview and submission use the same precedence.
func (c Config) Match(k string, a Input) (Rule, Input, error) {
	a, err := c.resolveInput(k, a)
	if err != nil {
		return Rule{}, a, err
	}
	for _, spec := range []string{a.Spec(), ""} {
		for _, r := range c.Rules {
			if r.Enabled && r.Kind == k && r.Model == a.Model && r.Spec == spec && len(r.Groups) > 0 {
				if !r.Failover {
					r.Groups = r.Groups[:1]
				}
				return r, a, nil
			}
		}
	}
	return Rule{}, a, errors.New("未配置该模型或规格的创作规则")
}
