package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
)

const creativeImageLimit = 10 << 20

func (x *Creative) prepareUpload(ctx context.Context, p *service.MCPPrincipal) (any, error) {
	id := "up-" + uuid.NewString()
	var expires time.Time
	err := x.db.QueryRowContext(ctx, `WITH expired AS (DELETE FROM creative_mcp_uploads WHERE expires_at<=now()) INSERT INTO creative_mcp_uploads(id,grant_id) VALUES($1,$2) RETURNING expires_at`, id, p.GrantID).Scan(&expires)
	return gin.H{"asset_id": id, "upload_url": creativeURL(x, ctx, "/settings/mcp?upload="+id), "expires_at": expires}, err
}
func (x *Creative) assetRequest(ctx context.Context, method, path string, body []byte, uid, key int64) ([]byte, error) {
	h := x.hub.relay
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(h.cfg.MediadBaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set(mediahub.HeaderTimestamp, ts)
	req.Header.Set(mediahub.HeaderSignature, mediahub.Sign(h.cfg.RelaySecret, ts, method, path, body))
	req.Header.Set(mediahub.HeaderUserID, fmt.Sprint(uid))
	req.Header.Set(mediahub.HeaderKeyID, fmt.Sprint(key))
	client := *h.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode/100 != 2 {
		return nil, creativeIssue("素材尚未上传、已使用或不可用")
	}
	return io.ReadAll(io.LimitReader(r.Body, creativeImageLimit+1))
}
func creativeImageType(data []byte) string {
	if len(data) > creativeImageLimit {
		return ""
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40000000 {
		return ""
	}
	switch format {
	case "png", "jpeg", "webp":
		return "image/" + format
	}
	return ""
}
func (x *Creative) upload(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	user, ok := middleware.GetAuthSubjectFromContext(c)
	id := c.Param("id")
	var app string
	if !ok || !x.enabled(ctx) || x.db.QueryRowContext(ctx, `SELECT g.client_name FROM creative_mcp_uploads u JOIN mcp_oauth_grants g ON u.grant_id=g.id JOIN users a ON a.id=g.user_id WHERE u.id=$1 AND g.user_id=$2 AND g.revoked_at IS NULL AND g.expires_at>now() AND u.expires_at>now()`, id, user.UserID).Scan(&app) != nil {
		response.NotFound(c, "上传链接无效或已过期")
		return
	}
	if c.Request.Method == "GET" {
		response.Success(c, gin.H{"app": app})
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, creativeImageLimit))
	if err != nil || creativeImageType(data) == "" {
		response.BadRequest(c, "请选择不超过 10 MiB、4000 万像素的 PNG、JPEG 或 WebP")
		return
	}
	if _, err = x.assetRequest(ctx, "PUT", "/creative-assets/"+id, data, user.UserID, 0); err != nil {
		response.Error(c, 409, "素材保存失败或链接已使用")
		return
	}
	response.Success(c, gin.H{"asset_id": id})
}

type creativeRef struct{ mime, data string }

func (x *Creative) references(ctx context.Context, p *service.MCPPrincipal, ids []string) ([]creativeRef, error) {
	var refs []creativeRef
	total := 0
	for _, id := range ids {
		var path string
		var key int64
		if strings.HasPrefix(id, "up-") {
			var stored string
			if x.db.QueryRowContext(ctx, `SELECT id FROM creative_mcp_uploads WHERE id=$1 AND grant_id=$2 AND expires_at>now()`, id, p.GrantID).Scan(&stored) != nil {
				return nil, creativeIssue("临时素材不存在或已过期")
			}
			path = "/creative-assets/" + stored
		} else {
			var task, file string
			err := x.db.QueryRowContext(ctx, `SELECT j.task_id,f.file_id,j.key_id FROM creative_mcp_task_lookup j JOIN media_generation_files f ON f.task_id=j.task_id AND f.api_key_id=j.key_id AND f.user_id=j.user_id WHERE j.grant_id=$1 AND j.user_id=$2 AND f.id=$3 AND f.ready AND f.deleted_at IS NULL AND f.content_type LIKE 'image/%'`, p.GrantID, p.UserID, id).Scan(&task, &file, &key)
			if err != nil {
				return nil, creativeIssue("请使用本授权下可访问的图片")
			}
			path = "/relay/tasks/" + task + "/files/" + file
		}
		data, err := x.assetRequest(ctx, "GET", path, nil, p.UserID, key)
		if err != nil {
			return nil, err
		}
		mime := creativeImageType(data)
		total += len(data)
		if mime == "" || total > 20<<20 {
			return nil, creativeIssue("参考图格式不支持或超过大小限制")
		}
		refs = append(refs, creativeRef{mime, base64.StdEncoding.EncodeToString(data)})
	}
	return refs, nil
}

// GPT Image uses pixel dimensions for both generation and edits. Keep the
// requested tier on the job and translate only the selected model's payload.
var creativeGPTSizes = map[string][3]string{
	"1:1":  {"1024x1024", "2048x2048", "2880x2880"},
	"3:2":  {"1536x1024", "2160x1440", "3456x2304"},
	"2:3":  {"1024x1536", "1440x2160", "2304x3456"},
	"16:9": {"1280x720", "2560x1440", "3840x2160"},
	"9:16": {"720x1280", "1440x2560", "2160x3840"},
	"4:3":  {"1024x768", "2048x1536", "3200x2400"},
	"3:4":  {"768x1024", "1536x2048", "2400x3200"},
	"21:9": {"1280x544", "2560x1088", "3840x1600"},
}

func creativePayload(platform, k string, a creation.Input, refs []creativeRef) (string, []byte) {
	path := "/v1/images/generations/async"
	fields := gin.H{"model": a.Model, "prompt": a.Prompt}
	var images []gin.H
	for _, r := range refs {
		images = append(images, gin.H{"image_url": "data:" + r.mime + ";base64," + r.data})
	}
	switch {
	case creation.IsVideo(k):
		path = "/v1/videos/generations"
		if a.Ratio != "" {
			fields["aspect_ratio"] = a.Ratio
		}
		fields["duration"] = a.Duration
		fields["resolution"] = a.Resolution
		if len(images) == 1 {
			fields["image"] = gin.H{"url": images[0]["image_url"]}
		} else if len(images) > 1 {
			fields["images"] = images
		}
	case platform == service.PlatformGemini:
		path = "/v1beta/models/" + a.Model + ":generateContent?async=true"
		parts := []gin.H{{"text": a.Prompt}}
		for _, r := range refs {
			parts = append(parts, gin.H{"inlineData": gin.H{"mimeType": r.mime, "data": r.data}})
		}
		settings := gin.H{"imageSize": a.Size}
		if a.Ratio != "" {
			settings["aspectRatio"] = a.Ratio
		}
		fields = gin.H{"contents": []gin.H{{"role": "user", "parts": parts}}, "generationConfig": gin.H{"imageConfig": settings, "responseModalities": []string{"IMAGE"}, "candidateCount": a.Count}}
	default:
		if service.IsGPTImageGenerationModel(a.Model) {
			if a.Ratio == "" {
				a.Ratio = "1:1"
			}
			sizes, ok := creativeGPTSizes[a.Ratio]
			if !ok {
				return "", nil
			}
			a.Size = sizes[map[string]int{"1K": 0, "2K": 1, "4K": 2}[a.Size]]
		} else if a.Ratio != "" {
			fields["aspect_ratio"] = a.Ratio
		}
		fields["size"] = a.Size
		fields["n"] = a.Count
		fields["response_format"] = "url"
		if k == creation.Edit {
			path = "/v1/images/edits/async"
			fields["images"] = images
		}
	}
	raw, _ := json.Marshal(fields)
	return path, raw
}
