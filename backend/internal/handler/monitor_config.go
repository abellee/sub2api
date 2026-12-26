package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *MCPOAuthHandler) SetMonitorConfigStore(store *service.MonitorConfigStore) {
	if h.cfg != nil && h.cfg.Totp.EncryptionKeyConfigured {
		h.syncStore = store
	}
}

func (h *MCPOAuthHandler) MonitorSyncURL(ctx context.Context) (string, error) {
	if h.syncStore == nil {
		return "", errors.New("Monitor sync requires a persistent encryption key")
	}
	resource, err := h.MonitorResourceURL(ctx)
	if err != nil {
		return "", err
	}
	return resource + "/sync", nil
}

func (h *MCPOAuthHandler) MonitorConfig(c *gin.Context) {
	kind := c.Param("kind")
	if kind == "team" {
		h.monitorTeam(c)
		return
	}
	if kind != "servers" && kind != "upstreams" {
		response.BadRequest(c, "未知的监控配置类型")
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		doc, err := h.syncStore.Load(ctx, subject.UserID, kind)
		if err != nil {
			response.Error(c, 500, "读取监控配置失败，请检查主站加密设置")
			return
		}
		if kind == "upstreams" {
			response.Success(c, gin.H{"revision": doc.Revision, "items": doc.Items, "teamAvailable": true})
			return
		}
		response.Success(c, doc)
		return
	}
	var doc service.MonitorConfig
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF || doc.Revision < 0 || doc.Items == nil {
		response.BadRequest(c, "监控配置格式不正确或超过 512 KB")
		return
	}
	ok, err := h.syncStore.Save(ctx, subject.UserID, kind, doc)
	if err != nil {
		response.Error(c, 500, "保存监控配置失败")
		return
	}
	if !ok {
		response.Error(c, 409, "其他设备已修改配置，请重新读取后再保存")
		return
	}
	response.Success(c, gin.H{"revision": doc.Revision + 1})
}

func (h *MCPOAuthHandler) monitorTeam(c *gin.Context) {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	ctx := c.Request.Context()
	var change service.TeamChange
	if c.Request.Method == http.MethodPut {
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&change) != nil || dec.Decode(new(any)) != io.EOF || change.Action == "" {
			response.BadRequest(c, "团队上游配置格式不正确")
			return
		}
		if change.Action != "retry" {
			item, err := h.syncStore.ChangeTeam(ctx, subject.UserID, change)
			var input service.TeamInputError
			switch {
			case errors.Is(err, service.ErrTeamConflict):
				response.Error(c, 409, err.Error())
			case errors.As(err, &input):
				response.Error(c, 422, err.Error())
			case err != nil:
				response.Error(c, 500, "保存团队上游失败，请检查主站配置")
			default:
				response.Success(c, item)
			}
			return
		}
	}
	rows, err := h.syncStore.TeamBalances(ctx, subject.UserID, change.Config.ID)
	if err != nil {
		response.Error(c, 500, "读取团队余额失败，请检查主站配置")
		return
	}
	response.Success(c, rows)
}
