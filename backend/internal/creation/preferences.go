package creation

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Entries of each media type are stored in fallback order, independent of the default.
type Favorite struct {
	Type           string   `json:"type"`
	ID             int64    `json:"id"`
	Alias          string   `json:"alias"`
	Description    string   `json:"description"`
	Default        bool     `json:"default"`
	PreferredModel string   `json:"preferred_model,omitempty"`
	Models         []string `json:"models"`
	BackupIDs      []int64  `json:"backup_ids,omitempty"`
}
type Preferences struct {
	Version  int64      `json:"version"`
	Custom   bool       `json:"custom"`
	Fallback bool       `json:"fallback"`
	Entries  []Favorite `json:"entries"`
}
type Capability struct {
	Kind  string   `json:"kind"`
	Model string   `json:"model"`
	Spec  string   `json:"spec"`
	Price *float64 `json:"base_price,omitempty"`
}
type Option struct {
	ID           int64        `json:"id"`
	Type         string       `json:"type"`
	Name         string       `json:"name"`
	Rate         float64      `json:"rate"`
	Capabilities []Capability `json:"capabilities"`
}

func Family(kind string) string {
	if IsVideo(kind) {
		return Video
	}
	return Image
}
func (p *Preferences) Validate(options []Option) error {
	if len(p.Entries) > 64 {
		return errors.New("最多保存 64 个分组")
	}
	names := map[string]bool{}
	used := map[[2]string]bool{}
	defaults := map[string]bool{}
	for i := range p.Entries {
		f := &p.Entries[i]
		if f.Models == nil {
			f.Models = []string{}
		}
		f.Alias = strings.TrimSpace(f.Alias)
		f.Description = strings.TrimSpace(f.Description)
		name := strings.ToLower(f.Alias)
		if name == "" || names[name] || utf8.RuneCountInString(name) > 40 || strings.IndexFunc(name, unicode.IsControl) >= 0 || utf8.RuneCountInString(f.Description) > 160 {
			return errors.New("分组名称需唯一且不超过 40 字，描述最多 160 字")
		}
		names[name] = true
		index := slices.IndexFunc(options, func(o Option) bool { return o.Type == f.Type && o.ID == f.ID })
		if index < 0 && !p.Custom {
			continue
		}
		if index < 0 {
			return errors.New("所选分组已不可用，请移除后保存")
		}
		o := options[index]
		if slices.ContainsFunc(p.Entries[:i], func(other Favorite) bool { return other.Type == f.Type && other.ID == f.ID }) {
			return errors.New("同类分组不能重复添加")
		}
		if f.Default {
			if defaults[f.Type] {
				return errors.New("每类只能设置一个默认分组")
			}
			defaults[f.Type] = true
		}
		if p.Custom && f.PreferredModel != "" && !slices.ContainsFunc(o.Capabilities, func(c Capability) bool { return c.Model == f.PreferredModel }) {
			return errors.New("该分组不支持所选主力模型，请重新选择")
		}
		if len(f.BackupIDs) > 15 {
			return errors.New("每个分组最多添加 15 个备用组")
		}
		for j, id := range f.BackupIDs {
			if id == f.ID || slices.Contains(f.BackupIDs[:j], id) {
				return errors.New("主分组和备用组不能重复")
			}
			if p.Custom && !slices.ContainsFunc(options, func(other Option) bool {
				return other.Type == f.Type && other.ID == id
			}) {
				return errors.New("备用组已不可用，请修改或移除")
			}
		}
		for _, m := range f.Models {
			key := [2]string{f.Type, m}
			if used[key] || !slices.ContainsFunc(o.Capabilities, func(c Capability) bool { return c.Model == m }) {
				return errors.New("模型默认分组重复或不支持该模型")
			}
			used[key] = true
		}
	}
	return nil
}

type UserDefault struct {
	Defaults
	Failover   bool               `json:"failover"`
	Candidates []DefaultCandidate `json:"candidates"`
}

type DefaultCandidate struct {
	Name  string `json:"name"`
	Model string `json:"model"`
}

// UserDefaults follows platform routing even for rules that aren't selectable.
func (c Config) UserDefaults(check GroupCheck, groupName func(int64) string) map[string]UserDefault {
	out := make(map[string]UserDefault, len(Kinds))
	for _, kind := range Kinds {
		rule, _, err := c.Match(kind, Input{})
		if err != nil {
			continue
		}
		d := UserDefault{Defaults: c.Defaults[kind], Failover: rule.Failover}
		for _, id := range rule.Groups {
			model := rule.ModelFor(id)
			if check(id, kind, model) == nil {
				d.Candidates = append(d.Candidates, DefaultCandidate{Name: groupName(id), Model: model})
			}
		}
		if len(d.Candidates) > 0 {
			out[kind] = d
		}
	}
	return out
}

// Options enumerates only specifications the operator exposed. A more specific
// rule overrides general ones, including when its group is unavailable to the user.
func (c Config) Options(check GroupCheck) []Option {
	var out []Option
	for _, r := range c.Rules {
		if !r.Enabled || !r.Selectable || !c.Defaults[r.Kind].Enabled {
			continue
		}
		specs := []string{"1K", "2K", "4K"}
		if IsVideo(r.Kind) {
			specs = []string{"480p", "720p", "1080p"}
		}
		for _, s := range specs {
			if r.Spec != "" && r.Spec != s {
				continue
			}
			if r.Spec == "" && slices.ContainsFunc(c.Rules, func(q Rule) bool { return q.Enabled && q.Kind == r.Kind && q.Model == r.Model && q.Spec == s }) {
				continue
			}
			for _, id := range r.Groups {
				model := r.ModelFor(id)
				if check(id, r.Kind, model) != nil {
					continue
				}
				family := Family(r.Kind)
				i := slices.IndexFunc(out, func(o Option) bool { return o.ID == id && o.Type == family })
				if i < 0 {
					i = len(out)
					out = append(out, Option{ID: id, Type: family})
				}
				cap := Capability{Kind: r.Kind, Model: model, Spec: s}
				if !slices.Contains(out[i].Capabilities, cap) {
					out[i].Capabilities = append(out[i].Capabilities, cap)
				}
			}
		}
	}
	return out
}

// Explicit backups belong to the alias. The global fallback never overrides a named group.
func (c Config) Select(k string, a Input, p Preferences, options []Option) (Rule, Input, error) {
	if !p.Custom || len(p.Entries) == 0 {
		if a.Group != "" {
			return Rule{}, a, errors.New("请先启用并配置个人分组")
		}
		return c.Match(k, a)
	}
	family := Family(k)
	spec := a.Spec()
	if spec == "" {
		spec = c.Defaults[k].Spec
	}
	var primary *Favorite
	for i := range p.Entries {
		f := &p.Entries[i]
		if f.Type != family {
			continue
		}
		if a.Group != "" {
			if strings.EqualFold(f.Alias, strings.TrimSpace(a.Group)) {
				primary = f
				break
			}
			continue
		}
		if a.Model != "" && slices.Contains(f.Models, a.Model) {
			primary = f
			break
		}
		if f.Default {
			primary = f
		}
	}
	if primary == nil {
		if a.Group != "" {
			return Rule{}, a, errors.New("未找到该名称的个人分组")
		}
		return c.Match(k, a)
	}
	matches := func(id int64, model, preferred string) string {
		for _, o := range options {
			if o.ID != id || o.Type != family {
				continue
			}
			first := ""
			for _, cap := range o.Capabilities {
				if cap.Kind != k || cap.Spec != spec || model != "" && cap.Model != model {
					continue
				}
				if cap.Model == preferred {
					return cap.Model
				}
				if first == "" || cap.Model == c.Defaults[k].Model {
					first = cap.Model
				}
			}
			return first
		}
		return ""
	}
	order := []Favorite{*primary}
	if len(primary.BackupIDs) > 0 {
		for _, id := range primary.BackupIDs {
			order = append(order, Favorite{Type: family, ID: id, Alias: primary.Alias})
		}
	} else if a.Group == "" && p.Fallback {
		for _, f := range p.Entries {
			if f.Type == family && f.ID != primary.ID {
				order = append(order, f)
			}
		}
	}
	ids := []int64{}
	aliases := map[int64]string{}
	requested := a.Model
	overrides := map[int64]string{}
	for _, f := range order {
		// A preference only applies to a supported operation/spec. Explicit model
		// requests stay pinned across every attempt.
		m := matches(f.ID, a.Model, f.PreferredModel)
		// Only a user's own backup list may change an unspecified model.
		if m == "" && len(primary.BackupIDs) > 0 && requested == "" && a.Model != "" {
			m = matches(f.ID, "", "")
		}
		if m == "" {
			continue
		}
		if len(ids) == 0 {
			a.Model = m
		} else if m != a.Model {
			overrides[f.ID] = m
		}
		ids = append(ids, f.ID)
		aliases[f.ID] = f.Alias
	}
	if len(ids) == 0 && a.Group == "" && a.Model != "" && !slices.Contains(primary.Models, a.Model) {
		return c.Match(k, a)
	}
	if len(ids) == 0 {
		return Rule{}, a, errors.New("个人分组不可用或不支持该操作、模型及规格，请调整创作设置")
	}
	// A selectable backup model may have no standalone platform rule.
	in, err := c.resolveInput(k, a)
	return Rule{Kind: k, Model: in.Model, Spec: spec, Groups: ids, Aliases: aliases, BackupModels: overrides, Failover: len(ids) > 1}, in, err
}
