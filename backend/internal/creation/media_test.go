package creation

import (
	"strings"
	"testing"
)

func TestCreativeVideoProfiles(t *testing.T) {
	for _, tc := range []struct {
		m, s              string
		duration, n, v, u int
		first, last, ok   bool
	}{
		{"seedance-2.5", "720p", 30, 0, 0, 0, true, true, true},
		{"seedance-2.5", "720p", 30, 0, 0, 0, true, false, false},
		{"seedance-2.5", "720p", 30, 0, 0, 0, false, true, false},
		{"seedance-2.5", "720p", 30, 1, 0, 0, true, true, false},
		{"seedance-2.5", "480p", 30, 30, 10, 10, false, false, true},
		{"muse-video-2.0", "720p", 60, 27, 1, 1, true, false, true},
		{"muse-video-2.0", "720p", 60, 28, 1, 1, true, false, false},
		{"muse-video-2.0", "720p", 30, 0, 0, 0, true, true, false},
		{"muse-video-2.0", "720p", 61, 0, 0, 0, false, false, false},
		{"omni-1.2-flash", "720p", 11, 3, 0, 0, false, false, false},
		{"omni-1.2-flash", "720p", 10, 3, 0, 0, false, false, true},
		{"seedance-2.5-4k-jm", "4k", 30, 30, 0, 10, false, false, true},
		{"seedance-2.5-4k-jm", "4k", 30, 30, 1, 0, false, false, false},
		{"seedance-2.5-4k-ru", "4k", 30, 30, 10, 10, false, false, true},
		{"seedance2.5-480p-md", "480p", 30, 30, 10, 10, false, false, true},
		{"seedance2.0-mini-720p-q1", "720p", 15, 9, 2, 2, false, false, false},
		{"seedance2.5-flash-480p-q1", "480p", 30, 10, 5, 5, false, false, true},
		{"seedance2.5-1080p-q1", "1080p", 30, 0, 1, 0, false, false, false},
		{"h3-base-fast-768p", "768p", 15, 9, 1, 2, false, false, true},
		{"h3-base-fast-768p", "720p", 15, 1, 0, 0, false, false, false},
		{"happywan-720p-jw", "720p", 45, 50, 10, 10, false, false, true},
		{"happywan-720p-jw", "720p", 45, 0, 0, 1, false, false, false},
	} {
		a := Input{Operation: "sample-02", Prompt: "test", Model: tc.m, Resolution: tc.s, Duration: tc.duration, References: make([]string, tc.n), Videos: make([]string, tc.v), Audios: make([]string, tc.u)}
		if tc.first {
			a.First = "a"
		}
		if tc.last {
			a.Last = "b"
		}
		k, e := a.Kind("media_generate_video")
		if e == nil {
			if a.HasVideoAssets() && k != Animate {
				t.Fatal(k)
			}
			e = Profile(a.Model, true, false).Check(a)
		}
		if (e == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, e)
		}
	}
}
func TestCreativeImageOptions(t *testing.T) {
	check := func(a Input, adobe, ok bool) {
		t.Helper()
		a.Operation = "image-02"
		a.Prompt = strings.Repeat("图", 11000)
		a.Size = "1K"
		a.Count = 1
		_, err := a.Kind("media_generate_image")
		if err == nil {
			err = Profile(a.Model, false, adobe).Check(a)
		}
		if (err == nil) != ok {
			t.Fatalf("%s: %v", a.Model, err)
		}
	}
	frames, zero := 16, 0
	check(Input{Model: "gpt-image-2.6", Format: "png", Frames: &frames}, false, false)
	check(Input{Model: "gpt-image-2.6", Format: "webp", Compression: &zero, Quality: "max", References: make([]string, 16)}, false, true)
	check(Input{Model: "gpt-image-2.6", Format: "svg", Dimensions: "1920x1080"}, false, true)
	check(Input{Model: "gpt-image-2.5", Mask: "mask"}, false, false)
	check(Input{Model: "gpt-image-2.5", Background: "transparent"}, false, false)
	check(Input{Model: "gpt-image-2.5-flare", Background: "transparent"}, true, false)
	check(Input{Model: "gemini-3.1-flash-image", IncludeText: true, Ratio: "8:1", References: make([]string, 14)}, false, true)
	check(Input{Model: "gemini-2.5-flash-image", References: make([]string, 4)}, false, false)
	check(Input{Model: "muse-image-2.0", Dimensions: "8192x2048", References: make([]string, 20)}, false, true)
}
func TestCreativeNativeSpecSelection(t *testing.T) {
	c := Initial()
	c.Defaults[Animate] = Defaults{Enabled: true, Model: "muse-video-2.0", Spec: "720p", Duration: 5}
	for _, model := range []string{"h3-movie-fast-768p", "seedance2.5-4k-q1"} {
		want := Profile(model, true, false).Specs[0]
		c.Rules = []Rule{{Enabled: true, Selectable: true, Model: model, Kind: Animate, Groups: []int64{2}}}
		options := c.Options(func(int64, string, string) error { return nil })
		if len(options) != 1 || len(options[0].Capabilities) != 1 {
			t.Fatal(options)
		}
		for _, custom := range []bool{false, true} {
			p := Preferences{Custom: custom, Entries: []Favorite{{ID: 2, Default: true, Type: Video, PreferredModel: model}}}
			_, a, err := c.Select(Animate, Input{Model: model}, p, options)
			if err != nil || a.Spec() != want {
				t.Fatal(a, err)
			}
		}
	}
}

func TestCreativeFrameIntent(t *testing.T) {
	partial := Input{Prompt: "第一张作为首帧，第二张作为尾帧", First: "A", References: []string{"B"}}
	if partial.ResolveFrameRoles() == nil {
		t.Fatal("missing last frame accepted")
	}
	for _, tc := range []struct {
		prompt, first, last string
		n                   int
		ok                  bool
	}{
		{"第二张开场、第一张结尾", "B", "A", 2, true},
		{"第二张开场，第一张结尾，镜头缓慢拉远", "B", "A", 2, true},
		{"图1作为首帧，图2作尾帧", "A", "B", 2, true},
		{"用第一张图做首帧", "A", "", 1, true},
		{"Use both as the first and last frames, hold the last frame", "", "", 2, false},
		{"两张图作为首尾帧", "", "", 2, false},
		{"图一首帧，图一尾帧", "", "", 2, false},
		{"把两个角色放在一起", "", "", 2, true},
	} {
		a := Input{Prompt: tc.prompt, References: []string{"A", "B"}[:tc.n]}
		err := a.ResolveFrameRoles()
		if (err == nil) != tc.ok || a.First != tc.first || a.Last != tc.last || (a.First != "" && len(a.References) > 0) {
			t.Fatalf("%+v %v", a, err)
		}
	}
}
