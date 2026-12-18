package handler

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/service"
	_ "golang.org/x/image/webp"
	"golang.org/x/sync/errgroup"
)

// Do not return resolved provider links in MCP responses or persist them in job metadata.
func (x *Creative) referenceURL(ctx context.Context, p *service.MCPPrincipal, id, kind string) (string, error) {
	if strings.HasPrefix(id, "https://") {
		return id, nil
	}
	if strings.HasPrefix(id, "r2-") && x.r2 != nil {
		link, err := x.r2.ReferenceURL(ctx, p.GrantID, id)
		if err != nil {
			return "", creativeIssue("临时素材不存在或已过期，请重新上传")
		}
		return link, nil
	}
	var link string
	err := x.db.QueryRowContext(ctx, `SELECT f.download_url FROM creative_mcp_task_lookup j JOIN media_generation_files f ON f.task_id=j.task_id AND f.api_key_id=j.key_id AND f.user_id=j.user_id WHERE j.grant_id=$1 AND j.user_id=$2 AND f.id=$3 AND f.ready AND f.deleted_at IS NULL AND f.content_type LIKE $4`, p.GrantID, p.UserID, id, kind+"/%").Scan(&link)
	if err != nil {
		return "", creativeIssue("请使用本授权下可用的对应类型素材或 HTTPS 直链")
	}
	return link, nil
}

type creativeSource struct {
	id, kind, link, mime string
	size                 int64
	width, height        int
	alpha                bool
}

func (s *creativeSource) inspect(b []byte) error {
	if s.kind == "image" {
		c, f, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || c.Width <= 0 || c.Height <= 0 || int64(c.Width)*int64(c.Height) > 40000000 {
			return creativeIssue("参考图无法读取或超过 4000 万像素")
		}
		s.width, s.height, s.mime = c.Width, c.Height, "image/"+f
		switch f {
		case "png":
			s.alpha = len(b) > 25 && (b[25] == 4 || b[25] == 6 || bytes.Contains(b, []byte("tRNS")))
		case "webp":
			s.alpha = len(b) > 24 && (string(b[12:16]) == "VP8X" && b[20]&16 != 0 || string(b[12:16]) == "VP8L" && b[24]&16 != 0)
		case "jpeg", "gif":
		default:
			return creativeIssue("不支持此参考图格式")
		}
		return nil
	}
	s.mime = http.DetectContentType(b)
	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		switch string(b[8:12]) {
		case "avif", "avis", "heic", "heix", "mif1", "msf1":
			return creativeIssue("不支持此素材格式")
		case "M4A ":
			s.mime = "audio/mp4"
		case "qt  ":
			s.mime = "video/quicktime"
		default:
			s.mime = "video/mp4"
		}
	} else if len(b) >= 2 && b[0] == 255 && b[1]&224 == 224 {
		if b[1]&6 == 0 {
			s.mime = "audio/aac"
		} else {
			s.mime = "audio/mpeg"
		}
	} else if bytes.HasPrefix(b, []byte("fLaC")) {
		s.mime = "audio/flac"
	} else if bytes.HasPrefix(b, []byte("OggS")) {
		s.mime = "audio/ogg"
	}
	if !strings.HasPrefix(s.mime, s.kind+"/") {
		return creativeIssue("参考视频或音频格式不匹配，请检查文件类型")
	}
	return nil
}
func (s *creativeSource) limit(l creation.Limits) int64 {
	switch s.kind {
	case "video":
		return int64(l.VideoMiB) << 20
	case "audio":
		return int64(l.AudioMiB) << 20
	}
	return int64(l.ImageMiB) << 20
}
func (s *creativeSource) load(ctx context.Context, x *Creative, p *service.MCPPrincipal, l creation.Limits) error {
	var err error
	limit := s.limit(l)
	s.link, err = x.referenceURL(ctx, p, s.id, s.kind)
	if err != nil {
		return err
	}
	b, n, err := service.ProbeCreativeReference(ctx, s.link, limit)
	if err != nil {
		return creativeIssue(fmt.Sprintf("请检查素材能否通过 HTTPS 直链打开，单个文件上限 %d MiB", limit>>20))
	}
	s.size = n
	return s.inspect(b)
}

// Keep identifiers intact across retries. Only the upstream payload receives the resolved URLs.
type creativeAssets map[string]*creativeSource

func (x *Creative) resolveMedia(ctx context.Context, p *service.MCPPrincipal, a creation.Input, l creation.Limits) (creativeAssets, error) {
	items := creativeAssets{}
	add := func(kind string, ids ...string) error {
		for _, id := range ids {
			if id == "" {
				return creativeIssue("素材编号不能为空")
			}
			if old := items[id]; old != nil && old.kind != kind {
				return creativeIssue("同一素材不能同时作为不同类型使用")
			}
			items[id] = &creativeSource{id: id, kind: kind}
		}
		return nil
	}
	if err := add("image", a.References...); err != nil {
		return nil, err
	}
	for _, id := range []string{a.First, a.Last, a.Mask} {
		if id != "" {
			if err := add("image", id); err != nil {
				return nil, err
			}
		}
	}
	if err := add("video", a.Videos...); err != nil {
		return nil, err
	}
	if err := add("audio", a.Audios...); err != nil {
		return nil, err
	}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(5)
	for _, s := range items {
		g.Go(func() error { return s.load(ctx, x, p, l) })
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return items, nil
}
func (items creativeAssets) links(ids []string) []string {
	links := make([]string, len(ids))
	for i, id := range ids {
		links[i] = items[id].link
	}
	return links
}

func (items creativeAssets) check(a creation.Input, l creation.Limits) error {
	if a.Mask != "" {
		mask, src := items[a.Mask], items[a.References[0]]
		if !mask.alpha || mask.width != src.width || mask.height != src.height || l.Family == "gpt" && mask.mime != src.mime {
			return creativeIssue("蒙版须带透明通道并与第一张图同尺寸，GPT 还须同格式")
		}
	}
	var total int64
	check := func(id string) error {
		if id == "" {
			return nil
		}
		s := items[id]
		total += s.size
		if s.size > s.limit(l) || l.TotalMiB > 0 && total > int64(l.TotalMiB)<<20 {
			return creativeIssue("素材大小超过当前模型限制，请压缩后再试")
		}
		if s.mime == "image/gif" && !l.GIFInput {
			return creativeIssue("该模型不接受 GIF 参考图")
		}
		if l.Family == "h3" && (s.kind == "video" && s.mime != "video/mp4" || s.kind == "audio" && s.mime != "audio/mpeg" && s.mime != "audio/wave" && s.mime != "audio/wav") {
			return creativeIssue(l.Note)
		}
		return nil
	}
	for _, ids := range [][]string{a.References, a.Videos, a.Audios, {a.First, a.Last, a.Mask}} {
		for _, id := range ids {
			if err := check(id); err != nil {
				return err
			}
		}
	}
	return nil
}
