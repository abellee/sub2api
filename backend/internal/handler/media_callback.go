package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *MediaHubController) mediaCallbackSettings(c *gin.Context) {
	userID, ok := h.libraryOwner(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	const unavailable = "回调设置暂不可用"
	if c.Request.Method == http.MethodDelete {
		if err := h.callbacks.Delete(ctx, userID); err != nil {
			response.Error(c, 503, unavailable)
			return
		}
		response.Success(c, gin.H{"url": ""})
		return
	}
	saved, err := h.callbacks.Load(ctx, userID, time.Time{})
	if err != nil {
		response.Error(c, 503, unavailable)
		return
	}
	if c.Request.Method == http.MethodGet {
		response.Success(c, gin.H{"url": saved.URL})
		return
	}
	var cfg service.MediaCallbackConfig
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(&cfg) != nil {
		response.Error(c, 400, "请检查回调设置")
		return
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.Secret == "" && cfg.URL == saved.URL {
		cfg.Secret = saved.Secret
	}
	if strings.TrimSpace(cfg.Secret) == "" || len(cfg.Secret) < 16 || len(cfg.Secret) > 256 {
		response.Error(c, 400, "请输入 16 至 256 字节的签名凭证")
		return
	}
	if !service.ValidMediaCallbackURL(ctx, cfg.URL) {
		response.Error(c, 400, "请填写可解析的公网 HTTPS 地址")
		return
	}
	if c.Request.Method == http.MethodPost {
		id := fmt.Sprintf("test_%d", time.Now().UnixNano())
		code, err := h.callbacks.Post(ctx, cfg, gin.H{"event": "callback.test", "event_id": id, "task_id": id, "status": "test"})
		if err != nil && code == 0 {
			response.Error(c, 502, "无法连接回调地址，请检查地址和 HTTPS 证书")
			return
		}
		response.Success(c, gin.H{"http_status": code})
		return
	}
	if cfg != saved {
		if err := h.callbacks.Save(ctx, userID, cfg); err != nil {
			response.Error(c, 503, unavailable)
			return
		}
	}
	response.Success(c, gin.H{"url": cfg.URL})
}

func (h *MediaHubController) notifyUser(ctx context.Context, n mediahub.TaskNotification) error {
	cfg, err := h.callbacks.Load(ctx, n.UserID, n.ReceivedAt)
	if err != nil || cfg.URL == "" {
		return err
	}
	body, err := h.relay.notificationBody(ctx, n)
	if err != nil {
		return err
	}
	_, err = h.callbacks.Post(ctx, cfg, body)
	return err
}

func (h *MediaHubRelayHandler) notificationBody(ctx context.Context, n mediahub.TaskNotification) (gin.H, error) {
	body := gin.H{"task_id": n.TaskID, "event": "task." + n.Status, "event_id": n.TaskID + "." + n.Status, "status": n.Status}
	switch n.Status {
	case "submit_unknown":
		body["status"] = "submitting"
	case "accepted":
		body["status"] = "processing"
	case "succeeded":
		if len(n.URLs) == 0 {
			return nil, errors.New("missing result links")
		}
		for _, raw := range n.URLs {
			u, err := url.Parse(raw)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || !strings.Contains(u.Path, "/downloads/"+n.TaskID+"/") {
				return nil, errors.New("invalid platform download URL")
			}
		}
		body["url"], body["urls"] = n.URLs[0], n.URLs
	case "failed":
		body["error"] = h.notificationFailure(ctx, n)
	}
	return body, nil
}

func (h *MediaHubRelayHandler) notificationFailure(ctx context.Context, n mediahub.TaskNotification) gin.H {
	in := mediahub.ForwardInput{MediadBaseURL: h.cfg.MediadBaseURL, RelaySecret: h.cfg.RelaySecret, UserID: n.UserID, KeyID: n.KeyID, GroupID: n.GroupID}
	upstream, raw := h.taskFailureContext(nil, ctx, in, n.TaskID, n.State)
	status, kind, message := taskFailureDefaults(n.Status, upstream)
	platform := service.PlatformOpenAI
	if h.oai != nil && h.oai.errorPassthroughService != nil && h.oai.apiKeyService != nil {
		key, err := h.oai.apiKeyService.GetByID(ctx, n.KeyID)
		if err != nil || key == nil || key.Group == nil {
			return gin.H{"type": kind, "message": message}
		}
		platform = key.Group.Platform
	}
	_, message, _ = h.resolveTaskFailure(nil, platform, upstream, mediaTaskErrorMessage(raw), status, message)
	return gin.H{"type": kind, "message": creativeSensitive.ReplaceAllString(message, "[redacted]")}
}
