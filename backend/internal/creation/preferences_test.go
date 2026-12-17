package creation

import (
	"errors"
	"slices"
	"testing"
)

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
		{Type: Image, Alias: "精品", ID: 30, Models: []string{"paint"}},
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
		{Image, Input{Model: "paint"}, []int64{30}}, {Image, Input{Model: "other"}, []int64{12}},
		{Image, Input{Model: "paint", Group: "DAILY"}, []int64{20}},
		{Image, Input{Group: "短片"}, nil}, {Image, Input{Group: "unknown"}, nil},
		{Image, Input{Group: "精品", Size: "4K"}, nil}, {Image, Input{Group: "daily", Model: "other"}, nil},
	} {
		r, _, err := c.Select(tc.k, tc.in, p, options)
		if (err == nil) != (tc.want != nil) || !slices.Equal(r.Groups, tc.want) {
			t.Errorf("%+v: %v %v", tc, r, err)
		}
	}
	p.Fallback = true
	r, _, err := c.Select(Image, Input{Model: "paint"}, p, options)
	if err != nil || !slices.Equal(r.Groups, []int64{30, 20}) || r.Aliases[20] != "daily" {
		t.Fatal(r, err)
	}
	r, _, err = c.Select(Image, Input{Group: "精品"}, p, options)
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
	for _, bad := range []Favorite{{Type: Image, ID: 30, Alias: "DAILY"}, {Type: Image, ID: 10, Alias: "hidden"}, {Type: Image, ID: 30, Alias: "x", Default: true}, {Type: Image, ID: 30, Alias: "x", Models: []string{"other"}}, {Type: Image, ID: 20, Alias: "duplicate"}} {
		p.Entries[1] = bad
		if p.Validate(options) == nil {
			t.Error(bad)
		}
	}
}

func TestCreativePersonalBackupModel(t *testing.T) {
	c := Initial()
	c.Defaults[Image] = Defaults{Enabled: true, Model: "paint", Spec: "1K", Count: 1}
	c.Rules = []Rule{{Enabled: true, Selectable: true, Kind: Image, Model: "paint", Groups: []int64{98, 183}, BackupModels: map[int64]string{183: "muse"}}}
	opts := c.Options(func(int64, string, string) error { return nil })
	p := Preferences{Custom: true, Fallback: true, Entries: []Favorite{
		{ID: 98, Type: Image, Alias: "main", Default: true},
		{ID: 183, Type: Image, Alias: "alt", Models: []string{"muse"}},
	}}
	if err := p.Validate(opts); err != nil {
		t.Fatal(err)
	}
	for _, in := range []Input{{Group: "alt"}, {Model: "muse"}} {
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
		t.Fatal("personal fallback must stay on the same model", r, err)
	}
	if _, _, err := c.Match(Image, Input{Model: "muse"}); err == nil {
		t.Fatal("backup exposed as a platform rule")
	}
}
