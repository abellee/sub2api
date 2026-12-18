package creation

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestCreativeBanana8K(t *testing.T) {
	check := func(int64, string, string) error { return nil }
	for _, kind := range []string{Image, Edit} {
		c := Initial()
		c.Defaults[kind] = Defaults{Enabled: true, Model: NanoBanana3, Spec: "8K", Count: 1}
		c.Rules = []Rule{{Enabled: true, Selectable: true, Kind: kind, Model: NanoBanana3, Spec: "8K", Groups: []int64{2}}}
		if err := c.Validate(check); err != nil {
			t.Fatal(err)
		}
		if _, a, err := c.Match(kind, Input{}); err != nil || a.Size != "8K" {
			t.Fatalf("default 8K rule: %+v %v", a, err)
		}
		c.Rules[0].Model = "gemini-3-pro-image"
		c.Defaults[kind] = Defaults{Enabled: true, Model: "gpt-image-2", Spec: "1K", Count: 1}
		c.Rules = append(c.Rules, Rule{Enabled: true, Kind: kind, Model: "gpt-image-2", Groups: []int64{1}})
		if err := c.Validate(check); err == nil {
			t.Fatal("accepted 8K on a 4K-only model")
		}
		c.Rules = nil
		opts := c.Options(check, GroupModels{ID: 1, Family: Image, Models: []string{"gpt-image-2"}}, GroupModels{ID: 2, Family: Image, Models: []string{NanoBanana3, "gemini-nano-banana-2.1"}})
		p := Preferences{Custom: true, Entries: []Favorite{{ID: 1, Type: Image, Alias: "生图", BackupIDs: []int64{2}}}}
		a := Input{Model: NanoBanana3, Group: "生图", Size: "8K"}
		r, in, err := c.Select(kind, a, p, opts)
		if err != nil || !slices.Equal(r.Groups, []int64{2}) || in.Size != "8K" || in.Model != NanoBanana3 {
			t.Fatalf("8K backup routing: %+v %+v %v", r, in, err)
		}
		for _, model := range []string{"gpt-image-2", "gemini-nano-banana-2.1"} {
			a.Model = model
			if _, _, err = c.Select(kind, a, p, opts); err == nil {
				t.Fatalf("unexpected 8K support for %s", a.Model)
			}
		}
	}
}

func TestCreativeUserDefaults(t *testing.T) {
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "4K", Ratio: "3:2", Count: 2}
	c.Defaults[Edit] = Defaults{Model: "disabled", Spec: "1K", Count: 1}
	c.Defaults[Video] = Defaults{Enabled: true, Model: "movie", Spec: "720p", Duration: 6}
	c.Defaults[Animate] = Defaults{Enabled: true, Model: "private", Spec: "1080p", Duration: 8}
	c.Rules = []Rule{
		{Enabled: true, Kind: Image, Model: "paint", Groups: []int64{1}},
		{Enabled: true, Kind: Image, Model: "paint", Spec: "4K", Groups: []int64{2, 3, 1}, Failover: true, BackupModels: map[int64]string{3: "backup"}},
		{Enabled: true, Kind: Edit, Model: "disabled", Groups: []int64{3}},
		{Enabled: true, Kind: Video, Model: "movie", Groups: []int64{4, 1}, Selectable: true},
		{Enabled: true, Kind: Animate, Model: "private", Groups: []int64{2}},
	}
	check := func(id int64, kind, model string) error {
		if id == 1 || id == 4 || (id == 3 && model == "backup") {
			return nil
		}
		return errors.New("unavailable")
	}
	names := map[int64]string{1: "same model", 3: "alternate", 4: "movie group"}
	name := func(id int64) string { return names[id] }
	got := c.UserDefaults(check, name)
	if len(got) != 2 || got[Image].Defaults != c.Defaults[Image] || got[Video].Defaults != c.Defaults[Video] {
		t.Fatalf("unexpected platform defaults: %+v", got)
	}
	want := []DefaultCandidate{{Name: "alternate", Model: "backup"}, {Name: "same model", Model: "paint"}}
	if !got[Image].Failover || !slices.Equal(got[Image].Candidates, want) {
		t.Fatalf("expected only available groups in attempt order: %+v", got[Image])
	}
	if got[Video].Failover || !slices.Equal(got[Video].Candidates, []DefaultCandidate{{Name: "movie group", Model: "movie"}}) {
		t.Fatalf("selectable groups must not enable failover: %+v", got[Video])
	}
	c.Rules[1].Failover = false
	if _, ok := c.UserDefaults(check, name)[Image]; ok {
		t.Fatal("used a disabled backup or less specific rule")
	}
}

func TestCreativePreferredModel(t *testing.T) {
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	c.Rules = []Rule{
		{Enabled: true, Selectable: true, Kind: Image, Model: "paint", Groups: []int64{1, 2}},
		{Enabled: true, Selectable: true, Kind: Image, Model: "pro", Spec: "1K", Groups: []int64{1, 2}},
	}
	options := c.Options(func(int64, string, string) error { return nil })
	p := Preferences{Custom: true, Entries: []Favorite{
		{Type: Image, ID: 1, Alias: "daily", PreferredModel: "pro", Default: true},
		{Type: Image, ID: 2, Alias: "studio", PreferredModel: "paint"},
	}}
	if err := p.Validate(options); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		in    Input
		group int64
		model string
	}{
		{Input{}, 1, "pro"},
		{Input{Group: "daily", Size: "4K"}, 1, "paint"},
		{Input{Group: "daily", Model: "paint"}, 1, "paint"},
		{Input{Model: "pro"}, 1, "pro"},
		{Input{Group: "studio"}, 2, "paint"},
		{Input{Group: "daily", Model: "pro"}, 1, "pro"},
	} {
		r, a, err := c.Select(Image, tc.in, p, options)
		if err != nil || !slices.Equal(r.Groups, []int64{tc.group}) || a.Model != tc.model {
			t.Fatal(tc, r, a, err)
		}
	}
	p.Entries[0].PreferredModel = "unknown"
	if p.Validate(options) == nil {
		t.Fatal("unsupported preferred model")
	}
}

func TestCreativeUploadLimits(t *testing.T) {
	if Initial().Upload.Enabled {
		t.Fatal("uploads must start disabled")
	}
	for _, u := range []UploadConfig{{true, 0, 30}, {true, -1, 1}, {true, 1, 0}, {true, 10, -1}} {
		if u.Validate() == nil {
			t.Fatal(u)
		}
	}
	start := time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)
	for _, u := range []UploadConfig{{true, 10, 30}, {true, 201, 31}, {true, 4096, 43200}, {true, 1024, 160000000}} {
		if err := u.Validate(); err != nil {
			t.Fatal(err)
		}
		if u.MaxBytes() != int64(u.MaxMiB)<<20 || u.ExpiresAt(start).Unix() != start.Unix()+int64(u.Minutes)*60 {
			t.Fatalf("incorrect size or expiry for %+v", u)
		}
	}
}

func TestCreativeExplicitGroupBackups(t *testing.T) {
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	c.Rules = []Rule{
		{Enabled: true, Selectable: true, Kind: Image, Model: "paint", Groups: []int64{1, 2, 3, 4}, BackupModels: map[int64]string{3: "alternative"}},
	}
	options := c.Options(func(int64, string, string) error { return nil })
	p := Preferences{Custom: true, Entries: []Favorite{
		{ID: 1, Alias: "daily", Type: Image, Default: true, BackupIDs: []int64{3, 2}},
		{ID: 4, Alias: "other", Type: Image},
	}}
	if err := p.Validate(options); err != nil {
		t.Fatal(err)
	}
	for _, in := range []Input{{}, {Group: "daily"}} {
		r, a, err := c.Select(Image, in, p, options)
		if err != nil || !r.Failover || !slices.Equal(r.Groups, []int64{1, 3, 2}) ||
			r.ModelFor(3) != "alternative" || r.ModelFor(2) != "paint" || r.Aliases[3] != "daily" || a.Size != "1K" {
			t.Fatal(r, a, err)
		}
	}
	r, a, err := c.Select(Image, Input{Model: "paint", Size: "4K"}, p, options)
	if err != nil || !slices.Equal(r.Groups, []int64{1, 2}) || a.Size != "4K" {
		t.Fatal(r, a, err)
	}
	r, _, err = c.Select(Image, Input{Group: "daily"}, p, options[1:])
	if err != nil || !slices.Equal(r.Groups, []int64{3, 2}) || r.ModelFor(3) != "alternative" || r.ModelFor(2) != "paint" {
		t.Fatal(r, err)
	}
	for _, ids := range [][]int64{{1}, {2, 2}, {98}, {99}} {
		p.Entries[0].BackupIDs = ids
		if p.Validate(append(options, Option{Type: Video, ID: 99})) == nil {
			t.Fatalf("accepted invalid list %+v", ids)
		}
	}
}

func TestCreativePersonalGroups(t *testing.T) {
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	c.Defaults[Video] = Defaults{Enabled: true, Model: "movie", Spec: "720p", Duration: 5}
	c.Rules = []Rule{
		{Enabled: true, Selectable: true, Kind: Image, Model: "paint", Groups: []int64{10, 20, 30}},
		{Enabled: true, Kind: Image, Model: "paint", Spec: "4K", Groups: []int64{11}},
		{Enabled: true, Kind: Image, Model: "other", Groups: []int64{12}},
		{Enabled: true, Selectable: true, Kind: Video, Model: "movie", Groups: []int64{10, 40}},
	}
	options := c.Options(func(id int64, _, _ string) error {
		if id == 10 {
			return errors.New("unavailable")
		}
		return nil
	})
	if len(options) != 3 {
		t.Fatal(options)
	}
	p := Preferences{Custom: true, Entries: []Favorite{
		{Type: Image, Alias: " daily ", ID: 20, Default: true},
		{Type: Image, Alias: "精品", ID: 30},
		{Type: Video, Alias: "短片", ID: 40, Default: true},
	}}
	if err := p.Validate(options); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		k    string
		in   Input
		want []int64
	}{
		{Image, Input{}, []int64{20}}, {Video, Input{}, []int64{40}},
		{Image, Input{Model: "paint"}, []int64{20}}, {Image, Input{Model: "other"}, nil},
		{Image, Input{Model: "paint", Group: "DAILY"}, []int64{20}},
		{Image, Input{Group: "短片"}, nil}, {Image, Input{Group: "unknown"}, nil},
		{Image, Input{Group: "精品", Size: "4K"}, nil}, {Image, Input{Group: "daily", Model: "other"}, nil},
	} {
		r, _, err := c.Select(tc.k, tc.in, p, options)
		if (err == nil) != (tc.want != nil) || !slices.Equal(r.Groups, tc.want) {
			t.Errorf("%+v: %v %v", tc, r, err)
		}
	}
	r, _, err := c.Select(Image, Input{Group: "精品"}, p, options)
	if err != nil || r.Failover || len(r.Groups) != 1 {
		t.Fatal(r, err)
	}
	if _, _, err = c.Select(Image, Input{Group: "精品"}, p, options[:1]); err == nil {
		t.Fatal("used revoked group")
	}
	p.Custom = false
	r, _, err = c.Select(Image, Input{}, p, options)
	if err != nil || !slices.Equal(r.Groups, []int64{10}) {
		t.Fatal(r, err)
	}
	if _, _, err = c.Select(Image, Input{Group: "daily"}, p, options); err == nil {
		t.Fatal("disabled alias")
	}
	p.Custom = true
	for _, bad := range []Favorite{{Type: Image, ID: 30, Alias: "DAILY"}, {Type: Image, ID: 10, Alias: "hidden"}, {Type: Image, ID: 30, Alias: "x", Default: true}} {
		p.Entries[1] = bad
		if p.Validate(options) == nil {
			t.Error(bad)
		}
	}
}

func TestCreativeRetiredRoutingSettings(t *testing.T) {
	var p Preferences
	if err := json.Unmarshal([]byte(`{"custom":true,"fallback":true,"entries":[
		{"id":1,"type":"image","alias":"daily","default":true},
		{"id":2,"type":"image","alias":"other","models":["paint","old"]}
	]}`), &p); err != nil {
		t.Fatal(err)
	}
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	c.Rules = []Rule{{Enabled: true, Selectable: true, Kind: Image, Model: "paint", Groups: []int64{2, 1}}}
	options := c.Options(func(int64, string, string) error { return nil })
	if err := p.Validate(options); err != nil {
		t.Fatal(err)
	}
	for _, input := range []Input{{}, {Model: "paint"}} {
		r, _, err := c.Select(Image, input, p, options)
		if err != nil || r.Failover || !slices.Equal(r.Groups, []int64{1}) {
			t.Fatal(r, err)
		}
		if _, _, err = c.Select(Image, input, p, options[:1]); err == nil {
			t.Fatal("unavailable default must not switch groups")
		}
	}
	p.Entries[0].Default = false
	r, _, err := c.Select(Image, Input{}, p, options)
	if err != nil || !slices.Equal(r.Groups, []int64{2}) {
		t.Fatal("no default should use platform rules", r, err)
	}
}

func TestCreativePersonalBackupModel(t *testing.T) {
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	c.Rules = []Rule{{Enabled: true, Selectable: true, Kind: Image, Model: "paint", Groups: []int64{98, 183}, BackupModels: map[int64]string{183: "muse"}}}
	opts := c.Options(func(int64, string, string) error { return nil })
	p := Preferences{Custom: true, Entries: []Favorite{
		{ID: 98, Type: Image, Alias: "main", Default: true},
		{ID: 183, Type: Image, Alias: "alt"},
	}}
	if err := p.Validate(opts); err != nil {
		t.Fatal(err)
	}
	for _, in := range []Input{{Group: "alt"}, {Group: "alt", Model: "muse"}} {
		r, a, err := c.Select(Image, in, p, opts)
		if err != nil || !slices.Equal(r.Groups, []int64{183}) || r.ModelFor(183) != "muse" || a.Model != "muse" || a.Size != "1K" {
			t.Fatal(r, a, err)
		}
	}
	if _, _, err := c.Select(Image, Input{Group: "alt", Model: "paint"}, p, opts); err == nil {
		t.Fatal("accepted unsupported model")
	}
	r, _, err := c.Select(Image, Input{}, p, opts)
	if err != nil || !slices.Equal(r.Groups, []int64{98}) {
		t.Fatal("unexpected personal group", r, err)
	}
	if _, _, err := c.Match(Image, Input{Model: "muse"}); err == nil {
		t.Fatal("backup exposed as a platform rule")
	}
}

func TestCreativePersonalBackupModels(t *testing.T) {
	cfg := Initial()
	cfg.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	cfg.Rules = []Rule{{Enabled: true, Selectable: true, Kind: Image, Model: "fine", Spec: "1K", Groups: []int64{2}}}
	opts := cfg.Options(func(int64, string, string) error { return nil },
		GroupModels{1, Image, []string{"paint"}},
		GroupModels{2, Image, []string{"paint", "fine"}},
		GroupModels{3, Image, []string{"paint", "sketch"}},
	)
	p := Preferences{Custom: true, Entries: []Favorite{
		{Type: Image, ID: 1, Alias: "daily", Default: true, BackupIDs: []int64{2, 3}, BackupModels: map[int64]string{2: "fine", 3: "sketch"}},
		{Type: Image, ID: 1, Alias: "direct", PreferredModel: "paint"},
	}}
	if err := p.Validate(opts); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input  Input
		groups []int64
		models []string
	}{
		{Input{}, []int64{1, 2, 3}, []string{"paint", "fine", "sketch"}},
		{Input{Group: "daily", Model: "paint"}, []int64{1, 2, 3}, []string{"paint", "paint", "paint"}},
		{Input{Model: "sketch"}, []int64{3}, []string{"sketch"}},
		{Input{Size: "4K"}, []int64{1, 3}, []string{"paint", "sketch"}},
		{Input{Group: "direct"}, []int64{1}, []string{"paint"}},
	} {
		r, in, err := cfg.Select(Image, tc.input, p, opts)
		if err != nil || !slices.Equal(r.Groups, tc.groups) || in.Model != tc.models[0] {
			t.Fatal(tc, r, in, err)
		}
		for i, g := range r.Groups {
			if r.ModelFor(g) != tc.models[i] {
				t.Fatal(tc, r)
			}
		}
	}
	p.Entries[0].BackupIDs = []int64{3, 2}
	r, _, err := cfg.Select(Image, Input{}, p, opts)
	if err != nil || !slices.Equal(r.Groups, []int64{1, 3, 2}) || r.ModelFor(3) != "sketch" || r.ModelFor(2) != "fine" {
		t.Fatal(r, err)
	}
	for _, bad := range []map[int64]string{{1: "paint"}, {2: "sketch"}, {99: "fine"}} {
		p.Entries[0].BackupModels = bad
		if p.Validate(opts) == nil {
			t.Fatal("accepted invalid backup", bad)
		}
	}
}
