package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

//go:embed r2_client.py
var r2Client []byte

func (x *Creative) UploadClient(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Data(200, "text/plain; charset=utf-8", r2Client)
}

// The MCP conversation contains only public SHA-256 challenges. The client
// proves possession directly to the host, outside the model's tool output.
func (x *Creative) prepareUpload(ctx context.Context, p *service.MCPPrincipal, cfg creation.UploadConfig, challenge string, challenges []string) (any, error) {
	if !cfg.Enabled {
		return nil, creativeIssue(creativeUploadDisabled)
	}
	if x.r2 == nil {
		return nil, creativeIssue("未配置 R2 直传")
	}
	settings, err := x.r2.Settings(ctx)
	if err != nil {
		return nil, err
	}
	limit := settings.API.Concurrency
	if challenge == "" && challenges == nil {
		base, err := x.oauth.oauthBaseURL()
		if err != nil {
			return nil, err
		}
		return gin.H{"client_url": base + "/reference/client.py", "sha256": fmt.Sprintf("%x", sha256.Sum256(r2Client)), "base_url": base + "/reference", "max_bytes": cfg.MaxBytes(), "max_files": limit,
			"instructions": "Download client_url over HTTPS from this MCP origin and verify sha256. For up to max_files selected files run python3 client.py BASE_URL FILE [FILE ...] once in a running terminal. Immediately pass its printed JSON object unchanged as media_prepare_upload arguments in one call. Keep the process alive through retries. Relay progress. Use each asset_id only after 100%, by file number in input order. Never inspect process memory, enable debug logging or print tokens or signed URLs. Without local execution or file access, ask for a direct HTTPS media link."}, nil
	}
	if challenge != "" {
		if challenges != nil {
			return nil, creativeIssue("请只提交单个上传编号或一组上传编号")
		}
		challenges = []string{challenge}
	}
	if len(challenges) == 0 || len(challenges) > limit {
		return nil, creativeIssue(fmt.Sprintf("每批可上传 1 到 %d 个文件，请分批上传", limit))
	}
	for _, value := range challenges {
		if data, err := hex.DecodeString(value); err != nil || len(data) != sha256.Size || strings.ToLower(value) != value {
			return nil, creativeIssue("请使用本地上传程序生成的新编号")
		}
	}
	// One statement approves the whole batch or none of it, including on duplicates.
	_, err = x.db.ExecContext(ctx, `WITH expired AS (DELETE FROM creative_mcp_uploads WHERE expires_at<=now())
        INSERT INTO creative_mcp_uploads(id,grant_id,expires_at)
        SELECT 'r2-'||v, $2, now()+interval '3 minutes' FROM unnest($1::text[]) AS v`, pq.Array(challenges), p.GrantID)
	if err != nil {
		return nil, creativeIssue("上传编号不可用，请重新启动上传程序")
	}
	return gin.H{"approved": true, "instructions": "Wait for all files. Use only successful asset_ids in the original file order."}, nil
}
func (x *Creative) UploadReference(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	proof := c.GetHeader("X-Upload-Token")
	if len(proof) != 64 || x.r2 == nil {
		c.AbortWithStatus(403)
		return
	}
	id := fmt.Sprintf("r2-%x", sha256.Sum256([]byte(proof)))
	var grant string
	action := c.Param("action")
	query := `SELECT grant_id FROM creative_mcp_uploads WHERE id=$1 AND expires_at>now()`
	if action == "status" {
		// Successful completion consumes the approval. Recover only a still usable file.
		query = `SELECT substr(owner_id,5) FROM r2_uploads WHERE id=$1 AND owner_id LIKE 'mcp:%'
            AND finished_at IS NOT NULL AND delete_at>now() AND retry_at IS NULL`
	}
	err := x.db.QueryRowContext(ctx, query, id).Scan(&grant)
	if errors.Is(err, sql.ErrNoRows) && (action == "begin" || action == "ready" || action == "status") {
		c.Status(http.StatusAccepted)
		return
	}
	if err != nil {
		c.AbortWithStatus(403)
		return
	}
	// Poll just the first challenge. This read never allocates a signed upload.
	if action == "ready" {
		c.Status(http.StatusNoContent)
		return
	}
	resource, err := x.Resource(ctx)
	if err != nil {
		c.AbortWithStatus(403)
		return
	}
	user, err := x.oauth.Service().CreativeUploadOwner(ctx, grant, resource)
	if err != nil {
		c.AbortWithStatus(403)
		return
	}
	defer func() {
		if status := c.Writer.Status(); status >= 400 && user != nil {
			msg := map[int]string{400: "素材格式或大小不符合上传要求", 403: "素材上传未开放", 409: "素材上传失败或已过期", 429: "已达到每用户同时上传数，请稍后重试", 503: "素材上传服务暂不可用"}[status]
			if msg != "" {
				entry := creativeOpsEntry(user.ID, creation.ErrorReport{Tool: "media_prepare_upload", Code: "upload_" + action}, status, msg)
				entry.RequestPath, entry.InboundEndpoint = c.Request.URL.Path, c.Request.URL.Path
				enqueueOpsErrorLog(x.ops, entry)
			}
		}
	}()
	cfg, err := x.config(ctx)
	if err != nil || !cfg.Enabled || !cfg.Upload.Enabled || x.hub.relay == nil {
		c.AbortWithStatus(403)
		return
	}
	owner := "mcp:" + grant
	switch action {
	case "status":
		c.JSON(200, gin.H{"asset_id": id, "progress": 100})
	case "begin":
		var in struct {
			Size int64  `json:"size"`
			MIME string `json:"mime_type"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ShouldBindJSON(&in) != nil || in.Size <= 0 || in.Size > cfg.Upload.MaxBytes() {
			c.AbortWithStatus(400)
			return
		}
		switch in.MIME {
		case "", "image/png", "image/jpeg", "image/webp", "image/gif", "video/mp4", "video/webm", "video/quicktime", "audio/mp4", "audio/mpeg", "audio/wav", "audio/flac", "audio/ogg", "audio/aac":
		default:
			c.AbortWithStatus(400)
			return
		}
		expires := cfg.Upload.ExpiresAt(time.Now())
		ticket, err := x.r2.BeginUpload(ctx, owner, id, service.R2UploadRequest{Size: in.Size, ContentType: in.MIME}, &expires)
		if infraerrors.Reason(err) == "UPLOAD_CONCURRENCY" {
			c.AbortWithStatus(http.StatusTooManyRequests)
			return
		}
		if err != nil {
			c.AbortWithStatus(409)
			return
		}
		if _, err = x.db.ExecContext(ctx, "UPDATE creative_mcp_uploads SET expires_at=$2 WHERE id=$1", id, expires); err != nil {
			c.AbortWithStatus(503)
			return
		}
		c.JSON(200, ticket)
	case "finish", "cancel":
		if _, err = x.r2.EndUpload(ctx, owner, id, action == "cancel"); err != nil {
			c.AbortWithStatus(409)
			return
		}
		_, _ = x.db.ExecContext(ctx, "DELETE FROM creative_mcp_uploads WHERE id=$1", id)
		if action == "cancel" {
			x.recordTransferFailure(c, user.ID)
			c.Status(204)
			return
		}
		c.JSON(200, gin.H{"asset_id": id, "progress": 100})
	default:
		c.AbortWithStatus(404)
	}
}

// Accept a fixed failure category only on an authenticated cancellation.
func (x *Creative) recordTransferFailure(c *gin.Context, userID int64) {
	var in struct {
		Reason string `json:"reason"`
		Status int    `json:"status"`
	}
	if json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1024)).Decode(&in) != nil {
		return
	}
	message := map[string]string{
		"timeout": "连接或传输超时", "connection": "连接中断", "dns": "域名解析失败",
		"certificate": "证书校验失败", "tls": "TLS 连接失败", "proxy": "代理配置不支持",
		"file": "本地文件读取失败", "address": "上传地址无效", "expired": "上传地址已过期",
		"http": "存储服务拒绝上传",
	}[in.Reason]
	if message == "" {
		return
	}
	if in.Reason == "http" && in.Status >= 300 && in.Status <= 599 {
		message += fmt.Sprintf("（HTTP %d）", in.Status)
	}
	report := creation.ErrorReport{Tool: "media_prepare_upload", Code: "upload_transfer", Field: in.Reason}
	entry := creativeOpsEntry(userID, report, http.StatusBadGateway, "客户端直传 R2 失败，"+message)
	entry.RequestPath, entry.InboundEndpoint = c.Request.URL.Path, c.Request.URL.Path
	entry.ErrorOwner = "client"
	enqueueOpsErrorLog(x.ops, entry)
}
