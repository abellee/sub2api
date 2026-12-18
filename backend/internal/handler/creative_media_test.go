package handler

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCreativeBanana8KPayload(t *testing.T) {
	for _, tc := range []struct{ size, ratio, want string }{
		{"8K", "3:2", "3:2"}, {"8k", "1:1", "1:1"}, {"7680x4320", "", "16:9"}, {"4320x7680", "", "9:16"},
	} {
		a := creation.Input{Model: creation.NanoBanana3, Size: tc.size, Ratio: tc.ratio, Count: 1, Prompt: "cat"}
		require.NoError(t, normalizeCreativeImageSize(&a))
		l := creation.Profile(a.Model, false, false)
		require.NoError(t, l.Check(a))
		require.Equal(t, "8K", a.Spec())
		path, raw := creativePayload(service.PlatformGemini, creation.Image, a, nil, l)
		require.Equal(t, "/v1beta/models/gemini-nano-banana-3:generateContent?async=true", path)
		require.Equal(t, tc.want, gjson.GetBytes(raw, "generationConfig.imageConfig.aspectRatio").String())
		require.Equal(t, "8K", mediaImageSize("gemini", raw))
		require.Equal(t, "4K", inflightEstimate(mediahub.Binding{}, a.Model, raw).ImageSize)
		_, _, model := (&MediaHubRelayHandler{accountResolver: geminiSizeResolver(t)}).resolveUpstream(context.Background(), 97, a.Model, mediaImageSize("gemini", raw))
		require.Equal(t, "gemini-nano-banana-3-8k", model)
	}
	require.Error(t, normalizeCreativeImageSize(&creation.Input{Model: creation.NanoBanana3, Size: "7680x4320", Ratio: "1:1"}))
	other := creation.Input{Model: "gemini-3-pro-image", Size: "7680x4320", Count: 1}
	require.NoError(t, normalizeCreativeImageSize(&other))
	require.Error(t, creation.Profile(other.Model, false, false).Check(other))
}

func TestCreativeFrameRoles(t *testing.T) {
	assets := creativeAssets{}
	for _, id := range []string{"one", "two", "music", "clip"} {
		assets[id] = &creativeSource{link: "https://example.test/" + id, size: 1, kind: "image"}
	}
	assets["clip"].kind = "video"
	assets["music"].kind = "audio"
	render := func(a creation.Input) gjson.Result {
		a.Prompt = "two cats"
		a.Operation = "video-02"
		a.Resolution = "720p"
		a.Duration = 6
		k, err := a.Kind("media_generate_video")
		require.NoError(t, err)
		require.Equal(t, creation.Animate, k)
		limits := creation.Profile(a.Model, true, false)
		require.NoError(t, limits.Check(a))
		require.NoError(t, assets.check(a, limits))
		_, raw := creativePayload(service.PlatformOpenAI, k, a, assets, limits)
		require.NotContains(t, string(raw), "base64")
		return gjson.ParseBytes(raw)
	}
	out := render(creation.Input{Model: "seedance-2.5", First: "two", Last: "one"})
	require.Equal(t, "https://example.test/two", out.Get("input_reference").String())
	require.Equal(t, "https://example.test/one", out.Get("last_frame").String())
	require.False(t, out.Get("reference_images").Exists())
	ordered := []string{"one", "two"}
	out = render(creation.Input{Model: "seedance-2.5", References: ordered})
	require.False(t, out.Get("last_frame").Exists())
	require.False(t, out.Get("input_reference").Exists())
	require.Equal(t, "https://example.test/two", out.Get("reference_images.1").String())
	require.Equal(t, "one", ordered[0])
	out = render(creation.Input{Model: "muse-video-2.0", First: "one", References: []string{"two"}, Videos: []string{"clip"}, Audios: []string{"music"}})
	require.Equal(t, "https://example.test/clip", out.Get("reference_videos.0").String())
	require.Equal(t, "https://example.test/music", out.Get("reference_audios.0").String())
	require.True(t, out.Get("input_reference").Exists())
	out = render(creation.Input{Model: "seedance-2.5-720p-ru", References: ordered, Videos: []string{"clip"}, Audios: []string{"music"}})
	require.Equal(t, "https://example.test/one", out.Get("images.0").String())
	require.True(t, out.Get("videos.0").Exists())
	require.True(t, out.Get("audios.0").Exists())
}
func TestCreativeImagePayloadOptions(t *testing.T) {
	a := creation.Input{Model: "gpt-image-2.5-flare", Size: "1K", Count: 1, Quality: "max", Background: "transparent", Ratio: "16:9", References: []string{"first"}, Mask: "mask"}
	l := creativeProfile(creation.Config{ImageProfiles: map[int64]string{2: "adobe"}}, &service.Group{ID: 2}, a.Model, false)
	require.NoError(t, l.Check(a))
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 8))))
	assets := creativeAssets{"first": {link: "https://example.test/first", kind: "image"}, "mask": {link: "https://example.test/mask", kind: "image"}}
	for _, s := range assets {
		require.NoError(t, s.inspect(buf.Bytes()))
	}
	require.NoError(t, assets.check(a, l))
	_, raw := creativePayload(service.PlatformOpenAI, creation.Edit, a, assets, l)
	require.Equal(t, "1280x720", gjson.GetBytes(raw, "size").String())
	require.Equal(t, "https://example.test/mask", gjson.GetBytes(raw, "mask.image_url").String())
	require.Equal(t, "transparent", gjson.GetBytes(raw, "background").String())
	assets["mask"].width++
	require.Error(t, assets.check(a, l))
	n, ms := 16, 80
	a = creation.Input{Model: "gpt-image-2.6", Format: "gif", Frames: &n, FrameMS: &ms, Prompt: "cat", Operation: "sample-02"}
	_, e := a.Kind("media_generate_image")
	require.NoError(t, e)
	a.Size = "1K"
	a.Count = 1
	l = creation.Profile(a.Model, false, false)
	require.NoError(t, l.Check(a))
	_, raw = creativePayload(service.PlatformOpenAI, creation.Image, a, nil, l)
	require.True(t, gjson.GetBytes(raw, "frame_count").Int() == 16)
	require.False(t, gjson.GetBytes(raw, "size").Exists())
	a = creation.Input{Model: "gemini-3-pro-image", IncludeText: true, Size: "2K", Count: 2}
	_, raw = creativePayload(service.PlatformGemini, creation.Image, a, nil, creation.Profile(a.Model, false, false))
	require.Equal(t, `["TEXT","IMAGE"]`, gjson.GetBytes(raw, "generationConfig.responseModalities").Raw)
}
func TestCreativeMediaOwnershipAndDetails(t *testing.T) {
	db, m, e := sqlmock.New()
	require.NoError(t, e)
	defer db.Close()
	x := Creative{db: db}
	p := &service.MCPPrincipal{GrantID: "grant-2", UserID: 2}
	m.ExpectQuery("SELECT f.download_url").WithArgs(p.GrantID, p.UserID, "asset", "video/%").WillReturnRows(sqlmock.NewRows([]string{"link"}).AddRow("https://example.test/video"))
	link, e := x.referenceURL(context.Background(), p, "asset", "video")
	require.NoError(t, e)
	require.Equal(t, "https://example.test/video", link)
	m.ExpectQuery("SELECT f.download_url").WithArgs(p.GrantID, p.UserID, "asset", "image/%").WillReturnRows(sqlmock.NewRows([]string{"link"}))
	_, e = x.referenceURL(context.Background(), p, "asset", "image")
	require.Error(t, e)
	require.NoError(t, m.ExpectationsWereMet())
	d := creativePublicFields([]byte(`{"video":{"duration":7},"usage":{"total_tokens":42},"candidates":[{"content":{"parts":[{"text":"hello"},{"text":"private","thought":true},{"inlineData":{"data":"private"}}]}}],"data":[{"revised_prompt":"cat"}]}`))
	require.Equal(t, []string{"hello"}, d["texts"])
	require.Equal(t, float64(7), d["duration_seconds"])
	require.Equal(t, []string{"cat"}, d["revised_prompts"])
	require.False(t, strings.Contains(creativeFailure("invalid_image private"), "private"))
}

func TestCreativeUnsupportedPrimary(t *testing.T) {
	x := Creative{}
	_, err := x.generate(context.Background(), &service.MCPPrincipal{UserID: 2}, &service.User{ID: 2}, creation.Input{First: "two", Last: "one", Resolution: "720p", Duration: 6}, creation.Rule{Kind: creation.Animate, Model: "muse-video-2.0", Groups: []int64{4, 5}, Failover: true, BackupModels: map[int64]string{5: "seedance-2.5"}}, []*service.Group{{ID: 4}, {ID: 5}}, creation.Config{}, "hash")
	require.ErrorContains(t, err, "不支持指定首尾帧")
}
