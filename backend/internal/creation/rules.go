package creation

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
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
	if u.Enabled && (u.MaxMiB < 1 || u.MaxMiB > 10 || u.Minutes < 1 || u.Minutes > 30) {
		return errors.New("参考图大小请设为 1–10 MiB，有效期请设为 1–30 分钟")
	}
	return nil
}

type Config struct {
	Upload   UploadConfig        `json:"upload"`
	Enabled  bool                `json:"enabled"`
	Version  int64               `json:"version"`
	Defaults map[string]Defaults `json:"defaults"`
	Rules    []Rule              `json:"rules"`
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
	switch k {
	case Video, Animate:
		return s == "480p" || s == "720p" || s == "1080p"
	case Image, Edit:
		return s == "1K" || s == "2K" || s == "4K"
	}
	return false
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
		if _, _, err := c.Match(k, Input{}); err != nil {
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
	UploadChallenge string   `json:"challenge,omitempty"`
	Group           string   `json:"group,omitempty"`
	Operation       string   `json:"operation_id,omitempty"`
	Task            string   `json:"task_id,omitempty"`
	Model           string   `json:"model,omitempty"`
	Prompt          string   `json:"prompt,omitempty"`
	References      []string `json:"references,omitempty"`
	Size            string   `json:"size,omitempty"`
	Resolution      string   `json:"resolution,omitempty"`
	Ratio           string   `json:"aspect_ratio,omitempty"`
	Count           int      `json:"count,omitempty"`
	Duration        int      `json:"duration_seconds,omitempty"`
	Limit           int      `json:"limit,omitempty"`
}

func (a Input) Kind(tool string) (string, error) {
	if !operationID.MatchString(a.Operation) || strings.TrimSpace(a.Prompt) == "" || len(a.Prompt) > 32000 || len(a.References) > 4 {
		return "", errors.New("需要 8–96 位操作标识、提示词，最多 4 张参考图")
	}
	if tool == "media_generate_video" {
		if a.Size != "" || a.Count != 0 {
			return "", errors.New("视频请使用 resolution 和 duration_seconds")
		}
		if len(a.References) > 0 {
			return Animate, nil
		}
		return Video, nil
	}
	if a.Resolution != "" || a.Duration != 0 {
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
	if a.Ratio == "" {
		a.Ratio = d.Ratio
	}
	if a.Ratio != "" && !aspect.MatchString(a.Ratio) {
		return a, errors.New("比例应为 16:9 等格式")
	}
	if IsVideo(k) {
		if a.Resolution == "" {
			a.Resolution = d.Spec
		}
		if a.Duration == 0 {
			a.Duration = d.Duration
		}
		if a.Duration < 1 || a.Duration > 15 {
			return a, errors.New("时长应为 1–15 秒")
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
