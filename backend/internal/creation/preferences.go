package creation

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only backups explicitly assigned to this favorite can follow it.
type Favorite struct {
	Type           string           `json:"type"`
	ID             int64            `json:"id"`
	Alias          string           `json:"alias"`
	Description    string           `json:"description"`
	Default        bool             `json:"default"`
	PreferredModel string           `json:"preferred_model,omitempty"`
	BackupIDs      []int64          `json:"backup_ids,omitempty"`
	BackupModels   map[int64]string `json:"backup_models,omitempty"`
}
type Preferences struct {
	Version int64      `json:"version"`
	Custom  bool       `json:"custom"`
	Entries []Favorite `json:"entries"`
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
func FindOption(options []Option, family string, id int64) *Option {
	for i := range options {
		if options[i].Type == family && options[i].ID == id {
			return &options[i]
		}
	}
	return nil
}

func (p *Preferences) Validate(options []Option) error {
	if len(p.Entries) > 64 {
		return errors.New("最多保存 64 个分组")
	}
	names := map[string]bool{}
	defaults := map[string]bool{}
	for i := range p.Entries {
		f := &p.Entries[i]
		f.Alias = strings.TrimSpace(f.Alias)
		f.Description = strings.TrimSpace(f.Description)
		name := strings.ToLower(f.Alias)
		if name == "" || names[name] || utf8.RuneCountInString(name) > 40 || strings.IndexFunc(name, unicode.IsControl) >= 0 || utf8.RuneCountInString(f.Description) > 160 {
			return errors.New("分组名称需唯一且不超过 40 字，描述最多 160 字")
		}
		names[name] = true
		o := FindOption(options, f.Type, f.ID)
		if o == nil && !p.Custom {
			continue
		}
		if o == nil {
			return errors.New("所选分组已不可用，请移除后保存")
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
			if !p.Custom {
				continue
			}
			backup := FindOption(options, f.Type, id)
			if backup == nil {
				return errors.New("备用组已不可用，请修改或移除")
			}
			if m := f.BackupModels[id]; m != "" && !slices.ContainsFunc(backup.Capabilities, func(c Capability) bool { return c.Model == m }) {
				return errors.New("备用组不支持所选模型，请重新选择")
			}
		}
		for id := range f.BackupModels {
			if !slices.Contains(f.BackupIDs, id) {
				return errors.New("请先添加对应的备用组")
			}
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

// GroupModels contains concrete model names from a user's active media bindings.
type GroupModels struct {
	ID     int64
	Family string
	Models []string
}

func videoSpec(model, fallback string) string {
	l := videoProfile(strings.ToLower(model))
	if len(l.Specs) == 1 {
		return l.Specs[0]
	}
	return fallback
}
func specsFor(kind string) []string {
	switch kind {
	case Video, Animate:
		return []string{"480p", "720p", "768p", "1080p", "4k"}
	case Image, Edit:
		return []string{"1K", "2K", "4K", "8K"}
	}
	return nil
}

// Options merges explicitly published rule models with each bound group's own catalog.
// Explicit capabilities keep their resolution limits.
func (c Config) Options(check GroupCheck, catalog ...GroupModels) []Option {
	var out []Option
	type groupKey struct {
		id     int64
		family string
	}
	bound := make(map[groupKey][]string, len(catalog))
	for _, group := range catalog {
		bound[groupKey{group.ID, group.Family}] = group.Models
	}
	indices := map[groupKey]int{}
	add := func(id int64, cap Capability) {
		if !slices.Contains(Profile(cap.Model, IsVideo(cap.Kind), false).Specs, cap.Spec) {
			return
		}
		key := groupKey{id, Family(cap.Kind)}
		i, ok := indices[key]
		if !ok {
			i = len(out)
			indices[key] = i
			out = append(out, Option{ID: id, Type: key.family})
		}
		if !slices.Contains(out[i].Capabilities, cap) {
			out[i].Capabilities = append(out[i].Capabilities, cap)
		}
	}
	for _, r := range c.Rules {
		if !r.Enabled || !c.Defaults[r.Kind].Enabled {
			continue
		}
		for _, s := range specsFor(r.Kind) {
			if r.Spec != "" && r.Spec != s {
				continue
			}
			if r.Spec == "" && slices.ContainsFunc(c.Rules, func(q Rule) bool { return q.Enabled && q.Kind == r.Kind && q.Model == r.Model && q.Spec == s }) {
				continue
			}
			for j, id := range r.Groups {
				if j > 0 && !r.Failover && !r.Selectable {
					break
				}
				model := r.ModelFor(id)
				// Keep the rule's spec for catalog models. A bound group with
				// no recognized model names can use its configured media rule.
				if !r.Selectable {
					names, ok := bound[groupKey{id, Family(r.Kind)}]
					if !ok || len(names) > 0 && !slices.Contains(names, model) {
						continue
					}
				}
				if check(id, r.Kind, model) != nil {
					continue
				}
				add(id, Capability{Kind: r.Kind, Model: model, Spec: s})
			}
		}
	}
	for _, group := range catalog {
		for _, kind := range Kinds {
			if Family(kind) != group.Family || !c.Defaults[kind].Enabled {
				continue
			}
			for _, model := range group.Models {
				if !modelName.MatchString(model) || check(group.ID, kind, model) != nil {
					continue
				}
				if i, ok := indices[groupKey{group.ID, group.Family}]; ok && slices.ContainsFunc(out[i].Capabilities, func(cap Capability) bool { return cap.Kind == kind && cap.Model == model }) {
					continue
				}
				for _, spec := range specsFor(kind) {
					add(group.ID, Capability{Kind: kind, Model: model, Spec: spec})
				}
			}
		}
	}
	return out
}

// Use the platform only when no personal group is selected for this media type.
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
		if f.Default {
			primary = f
			break
		}
	}
	if primary == nil {
		if a.Group != "" {
			return Rule{}, a, errors.New("未找到该名称的个人分组")
		}
		return c.Match(k, a)
	}
	matches := func(id int64, model, preferred string) string {
		o := FindOption(options, family, id)
		if o == nil {
			return ""
		}
		first := ""
		for _, cap := range o.Capabilities {
			want := spec
			if IsVideo(k) && a.Resolution == "" {
				want = videoSpec(cap.Model, spec)
			}
			if cap.Kind != k || cap.Spec != want || model != "" && cap.Model != model {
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
	ids := make([]int64, 0, 1+len(primary.BackupIDs))
	aliases := map[int64]string{}
	overrides := map[int64]string{}
	requested := a.Model
	for i, id := range append([]int64{primary.ID}, primary.BackupIDs...) {
		// A named model overrides all preferences. An explicit backup model
		// must support the current operation and resolution or we skip that backup.
		model, preferred := requested, primary.PreferredModel
		if i > 0 && requested == "" {
			model, preferred = primary.BackupModels[id], a.Model
		}
		m := matches(id, model, preferred)
		if m == "" {
			continue
		}
		if len(ids) == 0 {
			a.Model = m
		} else if m != a.Model {
			overrides[id] = m
		}
		ids = append(ids, id)
		aliases[id] = primary.Alias
	}
	if len(ids) == 0 {
		return Rule{}, a, errors.New("所选分组不可用或不支持本次请求，请指定其他分组或调整创作设置")
	}
	// A selectable backup model may have no standalone platform rule.
	in, err := c.resolveInput(k, a)
	return Rule{Kind: k, Model: in.Model, Spec: spec, Groups: ids, Aliases: aliases, BackupModels: overrides, Failover: len(ids) > 1}, in, err
}
