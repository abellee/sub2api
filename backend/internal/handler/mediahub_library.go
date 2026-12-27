package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lotteryd/api/events"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

var libraryID = regexp.MustCompile(`^mf[0-9a-f]{32}$`)

type libraryFileState struct {
	Remote    bool       `json:"remote"`
	TaskID    string     `json:"task_id"`
	FileID    string     `json:"file_id"`
	Available bool       `json:"available"`
	Deleted   bool       `json:"deleted"`
	Busy      bool       `json:"busy"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func (h *MediaHubController) RegisterUser(user *gin.RouterGroup, heavy ...gin.HandlerFunc) {
	if h.creative != nil {
		user.GET("/user/mcp/preferences", h.creative.preferences)
		user.PUT("/user/mcp/preferences", h.creative.preferences)
		user.GET("/user/mcp/history", h.creative.history)
	}
	g := user.Group("/media-files")
	g.GET("", h.listLibrary)
	g.GET("/retention", h.libraryRetention)
	g.POST("/delete", h.deleteLibrary)
	if h.callbacks != nil {
		g.GET("/callback", h.mediaCallbackSettings)
		g.PUT("/callback", h.mediaCallbackSettings)
		g.DELETE("/callback", h.mediaCallbackSettings)
		g.POST("/callback/test", append(heavy, h.mediaCallbackSettings)...)
	}
}

func (h *MediaHubController) libraryClient() *mediahub.ManagementClient {
	s := h.settings.Active()
	return &mediahub.ManagementClient{BaseURL: s.MediadBaseURL, Token: s.ManagementToken, HTTP: &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (h *MediaHubController) libraryRetention(c *gin.Context) {
	if _, ok := h.libraryOwner(c); !ok {
		return
	}
	raw, err := h.libraryClient().Request(c.Request.Context(), http.MethodGet, "/management/config", nil)
	var out struct {
		Active struct {
			Minutes                   *int64 `json:"file_retention_minutes"`
			Hours                     *int64 `json:"file_retention_hours"`
			DiskUsageThresholdPercent int    `json:"disk_usage_threshold_percent"`
		} `json:"active"`
	}
	if err != nil || json.Unmarshal(raw, &out) != nil {
		response.Error(c, 503, "文件保留时长暂不可用")
		return
	}
	minutes := out.Active.Minutes
	if minutes == nil && out.Active.Hours != nil && *out.Active.Hours >= 0 && *out.Active.Hours <= (1<<63-1)/60 {
		value := *out.Active.Hours * 60
		minutes = &value
	}
	if minutes == nil || *minutes < 0 || out.Active.DiskUsageThresholdPercent < 0 || out.Active.DiskUsageThresholdPercent > 100 {
		response.Error(c, 503, "文件保留时长暂不可用")
		return
	}
	response.Success(c, gin.H{"file_retention_minutes": *minutes, "disk_usage_threshold_percent": out.Active.DiskUsageThresholdPercent})
}

func (h *MediaHubController) libraryStates(ctx context.Context, userID int64, records []mediahub.ResultLink, remove bool) ([]libraryFileState, error) {
	type fileRef struct {
		TaskID string `json:"task_id"`
		FileID string `json:"file_id"`
	}
	refs := make([]fileRef, 0, len(records))
	for _, record := range records {
		refs = append(refs, fileRef{TaskID: record.TaskID, FileID: record.FileID})
	}
	path := "/management/files/status"
	if remove {
		path = "/management/files/delete"
	}
	raw, err := h.libraryClient().Request(ctx, http.MethodPost, path, gin.H{"user_id": userID, "files": refs})
	if err != nil {
		return nil, err
	}
	var out struct {
		Files []libraryFileState `json:"files"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if len(out.Files) != len(records) {
		return nil, errors.New("incomplete media response")
	}
	for i, state := range out.Files {
		if state.TaskID != records[i].TaskID || state.FileID != records[i].FileID {
			return nil, errors.New("mismatched media response")
		}
	}
	return out.Files, nil
}

func (h *MediaHubController) libraryOwner(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Error(c, 401, "请先登录")
		return 0, false
	}
	if h.links == nil {
		response.Error(c, 503, "媒体记录暂不可用")
		return 0, false
	}
	c.Header("Cache-Control", "private, no-store")
	return subject.UserID, true
}

type libraryItem struct {
	mediahub.ResultLink
	ExpiresAt *time.Time `json:"expires_at"`
	Remote    bool       `json:"remote"`
}

func (h *MediaHubController) listLibrary(c *gin.Context) {
	userID, ok := h.libraryOwner(c)
	if !ok {
		return
	}
	after := c.Query("after")
	kind := c.Query("kind")
	if kind != "" && kind != "image" && kind != "video" {
		response.Error(c, 400, "作品类型不正确")
		return
	}
	if c.Query("view") == "tasks" {
		h.listLibraryTasks(c, userID, after, kind)
		return
	}
	if after != "" && !libraryID.MatchString(after) {
		response.Error(c, 400, "分页位置不正确")
		return
	}
	records, next, err := h.links.LibraryPage(c.Request.Context(), userID, after, kind)
	if err != nil {
		response.Error(c, 503, "媒体记录加载失败")
		return
	}
	items := []libraryItem{}
	if len(records) > 0 {
		states, err := h.libraryStates(c.Request.Context(), userID, records, false)
		if err != nil {
			response.Error(c, 503, "媒体服务暂不可用，请稍后重试")
			return
		}
		for i, state := range states {
			if state.Available {
				items = append(items, libraryItem{records[i], state.ExpiresAt, state.Remote})
			}
		}
	}
	response.Success(c, gin.H{"items": items, "next_cursor": next})
}

type libraryTaskInfo struct {
	TaskID      string     `json:"task_id"`
	Model       string     `json:"model"`
	Kind        string     `json:"kind"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Status      string     `json:"status"`
	Progress    *float64   `json:"progress"`
}

func (h *MediaHubController) listLibraryTasks(c *gin.Context, userID int64, after, kind string) {
	var ids []string
	if selected := c.Query("ids"); selected != "" {
		ids = strings.Split(selected, ",")
	}
	watch := c.Query("watch")
	if len(ids) > 50 || len(after) > 160 || len(watch) > 160 || watch != "" && (after != "" || len(ids) > 0) {
		response.Error(c, 400, "任务查询参数不正确")
		return
	}
	ctx := c.Request.Context()
	params := gin.H{"user_id": userID, "after": after, "kind": kind, "ids": ids}
	if watch != "" {
		params["watch"] = watch
	}
	raw, err := h.libraryClient().Request(ctx, http.MethodPost, "/management/library/tasks", params)
	var page struct {
		Tasks []struct {
			libraryTaskInfo
			Files []libraryFileState `json:"files"`
		} `json:"tasks"`
		Next  string `json:"next_cursor"`
		Watch string `json:"watch_cursor"`
	}
	if err != nil || json.Unmarshal(raw, &page) != nil {
		response.Error(c, 503, "媒体服务暂不可用，请稍后重试")
		return
	}
	var ready []string
	for _, task := range page.Tasks {
		if task.Status == "succeeded" {
			ready = append(ready, task.TaskID)
		}
	}
	records, err := h.links.LibraryTaskLinks(ctx, userID, ready)
	if err != nil {
		response.Error(c, 503, "媒体记录加载失败")
		return
	}
	links := make(map[[2]string]mediahub.ResultLink, len(records))
	for _, record := range records {
		links[[2]string{record.TaskID, record.FileID}] = record
	}
	tasks := make([]libraryTaskInfo, 0, len(page.Tasks))
	items := make([]libraryItem, 0, len(records))
	for _, task := range page.Tasks {
		if task.Status == "succeeded" {
			before := len(items)
			for _, file := range task.Files {
				if link, ok := links[[2]string{task.TaskID, file.FileID}]; ok {
					items = append(items, libraryItem{link, file.ExpiresAt, file.Remote})
				}
			}
			if len(items) == before {
				continue
			}
		}
		tasks = append(tasks, task.libraryTaskInfo)
	}
	response.Success(c, gin.H{"tasks": tasks, "items": items, "next_cursor": page.Next, "watch_cursor": page.Watch})
}

func (h *MediaHubController) deleteLibrary(c *gin.Context) {
	userID, ok := h.libraryOwner(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	var in struct {
		IDs []string `json:"ids"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.IDs) == 0 || len(in.IDs) > 50 {
		response.Error(c, 400, "每次可删除 1 到 50 个文件")
		return
	}
	seen := map[string]bool{}
	for _, id := range in.IDs {
		if !libraryID.MatchString(id) || seen[id] {
			response.Error(c, 400, "文件编号不正确或重复")
			return
		}
		seen[id] = true
	}
	deleted, failed := []string{}, []string{}
	busy := []string{}
	records := []mediahub.ResultLink{}
	for _, id := range in.IDs {
		record, err := h.links.Get(c.Request.Context(), userID, id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && record.DeletedAt != nil) {
			deleted = append(deleted, id)
			continue
		}
		if err != nil {
			failed = append(failed, id)
			continue
		}
		records = append(records, *record)
	}
	if len(records) > 0 {
		states, err := h.libraryStates(c.Request.Context(), userID, records, true)
		if err != nil {
			response.Error(c, 503, "删除未完成，请重试")
			return
		}
		for i, state := range states {
			id := records[i].ID
			if !state.Deleted || h.links.MarkUserDeleted(c.Request.Context(), userID, records[i]) != nil {
				failed = append(failed, id)
				if state.Busy {
					busy = append(busy, id)
				}
			} else {
				deleted = append(deleted, id)
				events.Publish("media.deleted", userID, id, map[string]string{"source_id": records[i].TaskID, "resource": id, "reason": "manual"})
			}
		}
	}
	response.Success(c, gin.H{"deleted_ids": deleted, "failed_ids": failed, "busy_ids": busy})
}
