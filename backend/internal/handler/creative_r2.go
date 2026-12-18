package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

//go:embed r2_client.py
var r2Client []byte

func (x *Creative) UploadClient(c *gin.Context) { c.Data(200, "text/plain; charset=utf-8", r2Client) }

// The MCP conversation contains only a public SHA-256 challenge. The client
// proves possession directly to the host, outside the model's tool output.
func (x *Creative) prepareUpload(ctx context.Context, p *service.MCPPrincipal, cfg creation.UploadConfig, challenge string) (any, error) {
	if !cfg.Enabled {
		return nil, creativeIssue(creativeUploadDisabled)
	}
	if x.r2 == nil {
		return nil, creativeIssue("未配置 R2 直传")
	}
	if challenge == "" {
		base, err := x.oauth.oauthBaseURL()
		if err != nil {
			return nil, err
		}
		return gin.H{"client_url": base + "/reference/client.py", "sha256": fmt.Sprintf("%x", sha256.Sum256(r2Client)), "base_url": base + "/reference", "max_bytes": cfg.MaxMiB << 20,
			"instructions": "For one user-selected local image download client_url over HTTPS from this MCP origin, verify sha256, then run python3 client.py BASE_URL FILE in a running terminal. While it waits call media_prepare_upload with only the printed challenge. Relay progress and use the printed asset_id only after 100%. Never inspect process memory, enable debug logging or print tokens or signed URLs. Without local execution or file access, ask for an HTTPS image link."}, nil
	}
	if data, err := hex.DecodeString(challenge); err != nil || len(data) != 32 {
		return nil, creativeIssue("请使用本地上传程序生成的新编号")
	}
	_, err := x.db.ExecContext(ctx, `WITH expired AS (DELETE FROM creative_mcp_uploads WHERE expires_at<=now()) INSERT INTO creative_mcp_uploads(id,grant_id,expires_at) VALUES($1,$2,now()+interval '3 minutes')`, "r2-"+challenge, p.GrantID)
	if err != nil {
		return nil, creativeIssue("上传编号不可用，请重新启动上传程序")
	}
	return gin.H{"approved": true, "instructions": "Wait for the local client to finish. Only use its returned asset_id after 100%."}, nil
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
	err := x.db.QueryRowContext(ctx, `SELECT grant_id FROM creative_mcp_uploads WHERE id=$1 AND expires_at>now()`, id).Scan(&grant)
	if errors.Is(err, sql.ErrNoRows) && c.Param("action") == "begin" {
		c.Status(http.StatusAccepted)
		return
	}
	if err != nil {
		c.AbortWithStatus(403)
		return
	}
	resource, err := x.Resource(ctx)
	if err != nil {
		c.AbortWithStatus(403)
		return
	}
	if _, err = x.oauth.Service().CreativeUploadOwner(ctx, grant, resource); err != nil {
		c.AbortWithStatus(403)
		return
	}
	cfg, err := x.config(ctx)
	if err != nil || !cfg.Enabled || !cfg.Upload.Enabled || x.hub.relay == nil {
		c.AbortWithStatus(403)
		return
	}
	owner := "mcp:" + grant
	switch c.Param("action") {
	case "begin":
		var in struct {
			Size int64 `json:"size"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ShouldBindJSON(&in) != nil || in.Size <= 0 || in.Size > int64(cfg.Upload.MaxMiB)<<20 {
			c.AbortWithStatus(400)
			return
		}
		expires := time.Now().Add(time.Duration(cfg.Upload.Minutes) * time.Minute)
		ticket, err := x.r2.BeginUpload(ctx, owner, id, service.R2UploadRequest{Size: in.Size}, &expires)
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
		if _, err = x.r2.EndUpload(ctx, owner, id, c.Param("action") == "cancel"); err != nil {
			c.AbortWithStatus(409)
			return
		}
		_, _ = x.db.ExecContext(ctx, "DELETE FROM creative_mcp_uploads WHERE id=$1", id)
		if c.Param("action") == "cancel" {
			c.Status(204)
			return
		}
		c.JSON(200, gin.H{"asset_id": id, "progress": 100})
	default:
		c.AbortWithStatus(404)
	}
}
