package creation

import (
	"errors"
	"slices"
	"testing"
)

func TestCreativeMatch(t *testing.T) {
	c := Initial()
	c.Enabled = true
	c.Defaults[Image] = Defaults{Enabled: true, Model: "painter", Spec: "1K", Count: 1, Ratio: "1:1"}
	c.Rules = []Rule{
		{Enabled: true, Kind: Image, Model: "painter", Groups: []int64{7, 8}, Failover: true},
		{Enabled: true, Kind: Image, Model: "painter", Spec: "4K", Groups: []int64{9, 10}},
		{Enabled: true, Kind: Image, Model: "painter", Spec: "4K", Groups: []int64{11}},
	}
	if err := c.Validate(func(id int64, _, _ string) error {
		if id == 10 {
			return errors.New("unavailable")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		in   Input
		want []int64
	}{
		{Input{}, []int64{7, 8}}, {Input{Size: "4K"}, []int64{9}}, {Input{Size: "3K"}, nil}, {Input{Model: "other"}, nil}, {Input{Count: 11}, nil}, {Input{Ratio: "0:1"}, nil},
	} {
		r, a, err := c.Match(Image, test.in)
		if (err == nil) != (test.want != nil) || !slices.Equal(test.want, r.Groups) {
			t.Errorf("%v: %v %v", test.in, r, err)
		}
		if err == nil && (a.Count != 1 || a.Ratio != "1:1" || a.Model != "painter") {
			t.Fatal(a)
		}
	}
	c.Rules[1].Enabled = false
	r, _, _ := c.Match(Image, Input{Size: "4K"})
	if !slices.Equal(r.Groups, []int64{11}) {
		t.Fatal(r)
	}
	if _, _, err := c.Match(Edit, Input{}); err == nil {
		t.Fatal("operation not enabled")
	}
	c.Rules[0].Groups = []int64{8, 8}
	if c.Validate(func(int64, string, string) error { return nil }) == nil {
		t.Fatal("duplicate group")
	}
	c.Rules = nil
	if c.Validate(func(int64, string, string) error { return nil }) == nil {
		t.Fatal("missing default route")
	}
}
func TestCreativeKind(t *testing.T) {
	for _, k := range Kinds {
		a := Input{Prompt: "a tree", Operation: "operation-2"}
		tool := "media_generate_image"
		if IsVideo(k) {
			tool = "media_generate_video"
		}
		if k == Edit || k == Animate {
			a.References = []string{"img"}
		}
		if got, err := a.Kind(tool); got != k || err != nil {
			t.Fatal(got, err)
		}
	}
	if _, err := (Input{Prompt: "missing operation"}).Kind("media_generate_image"); err == nil {
		t.Fatal("missing operation")
	}
}
