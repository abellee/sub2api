package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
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
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
)

const creativeImageLimit = 10 << 20
const creativeUploadDisabled = "自动上传未开启，暂时无法下载你本地的图片或文件。请先自行上传到无需登录即可下载的位置。上传完成后，把 HTTPS 链接粘贴到浏览器地址栏，确认能直接打开图片或下载文件，再把链接发给我。"

// The upload token is sent in a header only. The public asset ID and the
// database row cannot be used to derive the write capability.
func uploadAssetID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "up-" + uuid.UUID(sum[:16]).String()
}

func (x *Creative) reserveImage(ctx context.Context, grant, id string, minutes int) (time.Time, error) {
	var expires time.Time
	err := x.db.QueryRowContext(ctx, `WITH expired AS (DELETE FROM creative_mcp_uploads WHERE expires_at<=now())
		INSERT INTO creative_mcp_uploads(id,grant_id,expires_at) VALUES($1,$2,now()+$3*interval '1 minute') RETURNING expires_at`, id, grant, minutes).Scan(&expires)
	return expires, err
}

func (x *Creative) prepareUpload(ctx context.Context, p *service.MCPPrincipal, cfg creation.UploadConfig) (any, error) {
	if !cfg.Enabled {
		return nil, creativeIssue(creativeUploadDisabled)
	}
	base, err := x.oauth.oauthBaseURL()
	if err != nil {
		return nil, err
	}
	token := rand.Text()
	id := uploadAssetID(token)
	expires, err := x.reserveImage(ctx, p.GrantID, id, cfg.Minutes)
	if err != nil {
		return nil, err
	}
	return gin.H{
		"asset_id": id, "expires_at": expires, "max_bytes": cfg.MaxMiB << 20,
		"upload_url": base + "/reference", "upload_token": token, "method": "PUT",
		"instructions": "Tell the user you are uploading the selected image. Automatically PUT only that file as raw bytes with X-Upload-Token set to upload_token, no redirects. Show live byte progress (curl --progress-bar --fail-with-body --upload-file FILE --output a temporary response file). Never display the token. Report completion and use asset_id only after HTTP 200. On error, stop and relay any upload guidance from the response.",
	}, nil
}

// Local clients can stream a user-selected image without putting the file
// contents into the conversation or giving the shell an OAuth access token.
func (x *Creative) UploadReference(c *gin.Context) {
	x.receiveImage(c, nil)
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
func (x *Creative) receiveImage(c *gin.Context, principal *service.MCPPrincipal) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	c.Header("Cache-Control", "no-store")
	var id string
	var uid int64
	var expires time.Time
	if principal == nil {
		token := c.GetHeader("X-Upload-Token")
		if token == "" {
			c.AbortWithStatus(401)
			return
		}
		id = uploadAssetID(token)
		var grant string
		resource, err := x.Resource(ctx)
		if err != nil || x.db.QueryRowContext(ctx, `SELECT grant_id,expires_at FROM creative_mcp_uploads WHERE id=$1 AND expires_at>now()`, id).Scan(&grant, &expires) != nil {
			c.AbortWithStatus(403)
			return
		}
		user, err := x.oauth.Service().CreativeUploadOwner(ctx, grant, resource)
		if err != nil {
			c.AbortWithStatus(403)
			return
		}
		uid = user.ID
	} else {
		uid = principal.UserID
		id = "up-" + uuid.NewString()
	}
	cfg, err := x.config(ctx)
	if err != nil || !cfg.Enabled || x.hub.relay == nil {
		c.JSON(403, gin.H{"error": "创作服务暂不可用"})
		return
	}
	if !cfg.Upload.Enabled {
		c.JSON(403, gin.H{"error": creativeUploadDisabled})
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, int64(cfg.Upload.MaxMiB)<<20))
	if err != nil || creativeImageType(data) == "" {
		c.JSON(400, gin.H{"error": fmt.Sprintf("请使用不超过 %d MiB、4000 万像素的 PNG、JPEG 或 WebP", cfg.Upload.MaxMiB)})
		return
	}
	if principal != nil {
		expires, err = x.reserveImage(ctx, principal.GrantID, id, cfg.Upload.Minutes)
		if err != nil {
			c.JSON(503, gin.H{"error": "无法保存参考图"})
			return
		}
	}
	ctx, stop := context.WithDeadline(ctx, expires)
	defer stop()
	if _, err = x.assetRequest(ctx, "PUT", "/creative-assets/"+id, data, uid, 0); err != nil {
		c.JSON(409, gin.H{"error": "素材保存失败或已上传，请勿继续生成"})
		return
	}
	c.JSON(200, gin.H{"asset_id": id, "expires_at": expires, "progress": 100, "message": "参考图上传完成"})
}

type creativeRef struct{ mime, data string }

func (x *Creative) referenceBytes(ctx context.Context, p *service.MCPPrincipal, id string) ([]byte, error) {
	if strings.Contains(id, "://") {
		data, err := service.DownloadCreativeReference(ctx, id, creativeImageLimit)
		if err != nil {
			return nil, creativeIssue("无法下载参考图。请用浏览器确认 HTTPS 直链无需登录即可打开，图片不超过 10 MiB。")
		}
		return data, nil
	}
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
	return x.assetRequest(ctx, "GET", path, nil, p.UserID, key)
}

func (x *Creative) references(ctx context.Context, p *service.MCPPrincipal, ids []string) ([]creativeRef, error) {
	var refs []creativeRef
	total := 0
	for _, id := range ids {
		data, err := x.referenceBytes(ctx, p, id)
		if err != nil {
			return nil, err
		}
		mime := creativeImageType(data)
		total += len(data)
		if mime == "" || total > 20<<20 {
			return nil, creativeIssue("请提供能直接打开的 PNG、JPEG 或 WebP 图片，每张不超过 10 MiB 和 4000 万像素，合计不超过 20 MiB。")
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
