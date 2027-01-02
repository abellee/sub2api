package handler

// MediaHubRelayHandler 把 sub2api 核心计费桥接到 mediahub SDK:
// - 冻结:复用 reserveInflightBalance(与 Grok 媒体同款在途预留)
// - 账号:复用 OpenAIGatewayService.SelectAccountForModel(分组内调度/故障转移)
// - 结算:复用 OpenAIGatewayService.RecordUsage(余额/配额/用量行全链路)
// 本文件是与核心逻辑的唯一衔接点;SDK 本体在 internal/mediahub(零核心依赖)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// MediaHubConfig 是 mediahub 的运行配置;从环境变量读取,
// 不改动 config.Config 结构,降低合并官方新版本时的冲突面。
type MediaHubConfig struct {
	// MediadBaseURL 是 mediad 服务地址(MEDIAHUB_MEDIAD_BASE_URL)。
	MediadBaseURL string
	// RelaySecret 是与 mediad 共享的中转签名密钥(MEDIAHUB_RELAY_SECRET)。
	RelaySecret string
	// CallbackSecret 是注册到 mediad 的回调签名密钥(MEDIAHUB_CALLBACK_SECRET)。
	CallbackSecret string
	// StorePath 是分组绑定存储文件(MEDIAHUB_STORE_PATH,默认 ./data/mediahub_bindings.json)。
	StorePath string
	// ForwardTimeout 是 mediad 通信及结果传输的上限(MEDIAHUB_FORWARD_TIMEOUT_SECONDS,默认 900)。
	ForwardTimeout time.Duration
	// SyncWait 是非流式生图返回任务号前的等待时长，未设置时为 90 秒。
	SyncWait time.Duration
}

// LoadMediaHubConfig 从环境变量装配配置。
func LoadMediaHubConfig() MediaHubConfig {
	cfg := MediaHubConfig{
		MediadBaseURL:  os.Getenv("MEDIAHUB_MEDIAD_BASE_URL"),
		RelaySecret:    os.Getenv("MEDIAHUB_RELAY_SECRET"),
		CallbackSecret: os.Getenv("MEDIAHUB_CALLBACK_SECRET"),
		StorePath:      os.Getenv("MEDIAHUB_STORE_PATH"),
	}
	if cfg.StorePath == "" {
		cfg.StorePath = filepath.Join("data", "mediahub_bindings.json")
	}
	timeoutSec := 900
	if v := os.Getenv("MEDIAHUB_FORWARD_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			timeoutSec = n
		}
	}
	cfg.ForwardTimeout = time.Duration(timeoutSec) * time.Second
	return cfg
}

// MediaHubRelayHandler 是媒体中转的 gin 处理器。
type MediaHubRelayHandler struct {
	creative *Creative
	oai      *OpenAIGatewayHandler
	accounts *service.GatewayService
	cfg      MediaHubConfig
	bindings *mediahub.BindingStore
	settle   *mediahub.SettleServer
	links    *mediahub.ResultLinkStore
	client   *http.Client
	// Select by the requested model before resolving the upstream variant.
	accountResolver   func(context.Context, int64, string) *service.Account
	settlementAccount func(context.Context, int64, int64, string, string) (*service.Account, error)
	// billingSink 是结算落点;生产为 mediaHubBillingSink,测试可替换。
	billingSink mediahub.SettlementSink
}

// mediaHubSettleChain records links before billing, then exposes them only after billing succeeds.
type mediaHubSettleChain struct{ h *MediaHubRelayHandler }

func (c *mediaHubSettleChain) Settle(req mediahub.SettleRequest) error {
	if c.h.oai != nil {
		c.h.oai.apiKeyService.RecordMediaOutcome(req.Ctx, req.GroupID, req.Model, req.RequestID, mediaHubOutcome(req))
	}
	if c.h.oai != nil && req.MonitorAttempt != "" {
		c.h.oai.gatewayService.FinishMediaAttempt(req.GroupID, req.AccountID, req.MonitorAttempt, req.Status == "succeeded", req.ResponseStatus)
	}
	if err := c.settle(req); err != nil {
		return err
	}
	if c.h.oai != nil {
		ctx := req.Ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if err := c.h.oai.billingCacheService.ReleaseAsyncInflight(ctx, req.UserID, req.ReservationID); err != nil {
			return &mediahub.SettlementFailure{Reason: "release", Err: err}
		}
		// Only the signed terminal callback reports a failed generation. Polling
		// the same task never inserts another error or depends on a live client.
		if req.CreativeOperation != "" {
			var failure *service.OpsInsertErrorLogInput
			if req.Status == "failed" {
				failure = c.h.creativeTaskError(ctx, req)
			}
			if c.h.creative != nil {
				if err := c.h.creative.finishJob(ctx, req, failure); err != nil {
					return &mediahub.SettlementFailure{Reason: "creative_history", Err: err}
				}
			}
			if failure != nil {
				enqueueOpsErrorLog(c.h.oai.opsService, failure)
			}
		}
	}
	return nil
}

func (c *mediaHubSettleChain) settle(req mediahub.SettleRequest) error {
	ctx := req.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Status == "succeeded" && len(req.Files) > 0 {
		if err := c.h.links.Prepare(ctx, req, c.h.cfg.MediadBaseURL); err != nil {
			return &mediahub.SettlementFailure{Reason: "register", Err: err}
		}
		if err := c.h.billingSink.Settle(req); err != nil {
			return err
		}
		if err := c.h.links.MarkReady(ctx, req.UserID, req.TaskID); err != nil {
			return &mediahub.SettlementFailure{Reason: "publish", Err: err}
		}
		return nil
	}
	return c.h.billingSink.Settle(req)
}

// NewMediaHubRelay 构建媒体中转处理器;oai 提供计费/调度/冻结等核心能力。
// mediad 未配置(MEDIAHUB_MEDIAD_BASE_URL 为空)时返回错误,路由注册方据此跳过。
func NewMediaHubRelay(oai *OpenAIGatewayHandler) (*MediaHubRelayHandler, error) {
	return newMediaHubRelay(oai, LoadMediaHubConfig())
}

func newMediaHubRelay(oai *OpenAIGatewayHandler, cfg MediaHubConfig) (*MediaHubRelayHandler, error) {
	if oai == nil {
		return nil, errors.New("mediahub: openai gateway handler is nil")
	}
	if cfg.MediadBaseURL == "" {
		return nil, errors.New("mediahub: MEDIAHUB_MEDIAD_BASE_URL is not configured")
	}
	bindings, err := mediahub.NewBindingStore(cfg.StorePath)
	if err != nil {
		return nil, fmt.Errorf("mediahub: load bindings: %w", err)
	}
	h := &MediaHubRelayHandler{
		oai:      oai,
		cfg:      cfg,
		bindings: bindings,
		client:   &http.Client{Timeout: 0}, // 超时由请求 context 控制
	}
	h.accountResolver = h.resolveAccount
	h.settlementAccount = oai.gatewayService.MediaSettlementAccount
	h.billingSink = &mediaHubBillingSink{h: h}
	h.settle = mediahub.NewSettleServer(
		func() string { return cfg.CallbackSecret },
		&mediaHubSettleChain{h: h},
		24*time.Hour,
	)
	return h, nil
}

// Bindings 暴露绑定存储(管理接口用)。
func (h *MediaHubRelayHandler) Bindings() *mediahub.BindingStore { return h.bindings }

// Config 返回运行配置(管理接口用;不含密钥明文)。
func (h *MediaHubRelayHandler) Config() MediaHubConfig { return h.cfg }

// Relay 是客户端媒体请求入口:ANY /media/*path(apiKey 鉴权后到达)。
// /media/files/* 返回用户的下载记录或跳转到中转服务，其余转发 mediad。
func (h *MediaHubRelayHandler) Relay(c *gin.Context) {
	started := time.Now()
	c.Set(mediaRequestStartedKey, started)
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "invalid api key"}})
		return
	}
	subject, _ := middleware2.GetAuthSubjectFromContext(c)
	path := c.Param("path")
	if strings.HasPrefix(path, "/files") {
		h.serveFiles(c, subject.UserID, path)
		return
	}
	gid := int64(0)
	if apiKey.GroupID != nil {
		gid = *apiKey.GroupID
	}
	// 任务状态轮询:GET /media/tasks/{id}(兼容 /media/relay/tasks/{id})→
	// 签名 GET 转发,任务归属由 mediad 按身份头强制校验。
	if trimmed := strings.TrimPrefix(path, "/"); strings.HasPrefix(trimmed, "tasks/") || strings.HasPrefix(trimmed, "relay/tasks/") {
		taskID := strings.TrimPrefix(strings.TrimPrefix(trimmed, "relay/"), "tasks/")
		h.taskStatus(c, subject.UserID, apiKey.ID, gid, taskID)
		return
	}
	binding, ok := h.bindings.Get(gid)
	if !ok || !binding.Enabled {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"type": "not_found_error", "message": "media relay is not enabled for this group"}})
		return
	}
	if c.GetString(mediaProtocolKey) == "grok_video" {
		binding.SchemaID = binding.VideoSchemaID
		binding.EstimateKind = "video"
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, (128<<20)+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"type": "invalid_request_error", "message": "read body failed"}})
		return
	}
	if len(body) > 128<<20 {
		c.JSON(413, gin.H{"error": gin.H{"message": "media request is too large"}})
		return
	}
	contentType := c.GetHeader("Content-Type")
	if protocol := c.GetString(mediaProtocolKey); protocol == "openai" || protocol == "openai_async" {
		body, contentType = service.ResolveOpenAIImagesReferenceSize(c.Request.Context(), apiKey.Group, body, contentType)
	}
	clientPath := c.Param("path")
	metadata := body
	if c.GetString(mediaProtocolKey) != "" {
		clientPath = strings.TrimSuffix(c.Request.URL.Path, "/async")
		if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
			metadata, err = service.MediaImageMultipartMetadata(body, contentType)
			if err != nil {
				mediaStandardError(c, 400, err.Error())
				return
			}
		}
	}
	model := gjson.GetBytes(metadata, "model").String()
	if c.GetString(mediaProtocolKey) != "" {
		if c.GetString(mediaProtocolKey) == "gemini_interactions" || c.GetString(mediaProtocolKey) == "gemini_interactions_async" {
			if model == "" || gjson.GetBytes(metadata, "model").Type != gjson.String || !gjson.ValidBytes(metadata) {
				mediaStandardError(c, 400, "model is required")
				return
			}
			if !gjson.GetBytes(metadata, "input").Exists() {
				mediaStandardError(c, 400, "input is required")
				return
			}
			if service.GeminiImageGenerationDenied(apiKey.Group, metadata, model) {
				mediaStandardError(c, 400, service.ImageGenerationPermissionMessage())
				return
			}
			if decision := h.oai.checkSecurityAudit(c, requestLogger(c, "handler.gemini_interactions"), apiKey, subject, "gemini_interactions", model, metadata); decision != nil && !decision.AllowNextStage {
				googleSecurityAuditError(c, decision)
				return
			}
			if gjson.GetBytes(metadata, "background").Bool() || c.Query("async") == "true" {
				c.Set(mediaProtocolKey, "gemini_interactions_async")
			}
		} else if strings.HasPrefix(c.GetString(mediaProtocolKey), "gemini") {
			model = c.GetString(mediaModelKey)
			if decision := h.oai.checkSecurityAudit(c, requestLogger(c, "handler.gemini_media"), apiKey, subject, service.ContentModerationProtocolGemini, model, metadata); decision != nil && !decision.AllowNextStage {
				googleSecurityAuditError(c, decision)
				return
			}
		} else if c.GetString(mediaProtocolKey) != "grok_video" {
			if strings.HasSuffix(c.GetString(mediaProtocolKey), "_async") && gjson.GetBytes(metadata, "stream").Bool() {
				mediaStandardError(c, 400, "async image requests do not support stream=true")
				return
			}
			format := gjson.GetBytes(metadata, "response_format").String()
			if format != "" && format != "url" && format != "b64_json" {
				mediaStandardError(c, 400, "response_format must be url or b64_json")
				return
			}
			if model == "" {
				model = "gpt-image-2"
				if strings.HasPrefix(c.GetString(mediaProtocolKey), "grok_image") {
					model = "grok-imagine-image"
				}
			}
		}
	}
	if strings.HasPrefix(c.GetString(mediaProtocolKey), "grok_image") && model == "grok-imagine" {
		model = "grok-imagine-image-quality"
	}
	if c.GetString(mediaProtocolKey) == "grok_video" && model == "" {
		model = "grok-imagine-video"
	}

	protocol := strings.TrimSuffix(c.GetString(mediaProtocolKey), "_async")
	imageSize := mediaImageSize(protocol, metadata)
	estimate := mediaInflightEstimate(binding, model, metadata, imageSize)

	// 冻结:媒体生成为完成后计费,按绑定声明的估算口径在途预留,
	// 防止并发击穿与弃单白嫖(查询/轮询不冻结,不拦截用户取回已付费结果)。
	// h.oai 为 nil 仅出现在测试夹具(生产由 NewMediaHubRelay 强制非 nil)。
	if h.oai != nil {
		subscription, _ := middleware2.GetSubscriptionFromContext(c)
		inflightDone, inflightErr := reserveInflightBalance(c, h.oai.billingCacheService, h.oai.gatewayService,
			apiKey, subscription, estimate)
		if inflightErr != nil {
			status, code, message, _ := billingErrorDetails(inflightErr)
			c.JSON(status, gin.H{"error": gin.H{"type": code, "message": message}})
			return
		}
		defer inflightDone()
	}

	// 先按用户请求的模型选择账号，再匹配这个账号的分辨率档位。
	routeSize := mediaModelSize(binding, protocol, metadata, imageSize)
	selection := context.WithValue(context.Background(), ctxkey.Group, apiKey.Group)
	if routeSize == "8K" && c.Request.Context().Value(creativeAttemptKey{}) != nil {
		selection = service.WithRequiredImageVariant(selection, routeSize)
	}
	var monitored *service.ErrorAttempt
	account := h.accountResolver(selection, gid, model)
	excluded := map[int64]struct{}{}
	for account != nil && h.oai != nil {
		var allowed bool
		monitored, allowed = h.oai.gatewayService.BeginErrorAttempt(c.Request.Context(), &gid, account, "")
		if allowed {
			break
		}
		excluded[account.ID] = struct{}{}
		account, _ = h.oai.gatewayService.SelectAccountForModelWithExclusions(selection, &gid, "", model, excluded)
	}
	accountID, upstreamURL, credential, upstreamModel := mediaAccountTarget(account, model, routeSize)
	if accountID <= 0 || upstreamURL == "" || credential == "" {
		monitored.Finish(c.Request.Context(), nil, nil)
		if attempt, _ := c.Request.Context().Value(creativeAttemptKey{}).(*creativeAttempt); attempt != nil {
			attempt.unavailable = true
		}
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"type": "not_found_error", "message": "no media account configured for this group"}})
		return
	}

	// Only record the selection. A submission can reuse a task without forwarding again.
	c.Set(opsAccountIDKey, accountID)
	ctx, cancel := context.WithTimeout(c.Request.Context(), h.cfg.ForwardTimeout)
	defer cancel()
	reservation := service.InflightReservationFromContext(c.Request.Context())
	reservationID := reservation.KeepForAsync()

	var references map[string]mediahub.CreativeReference
	var operation string
	if trace, _ := ctx.Value(creativeTraceKey{}).(*creativeTrace); trace != nil {
		operation = trace.report.Operation
	}
	if attempt, _ := ctx.Value(creativeAttemptKey{}).(*creativeAttempt); attempt != nil {
		references = attempt.references
		attempt.sent = true
	}
	resp, err := mediahub.Forward(ctx, h.client, mediahub.ForwardInput{
		MonitorAttempt:  monitored.Token(),
		MediadBaseURL:   h.cfg.MediadBaseURL,
		RelaySecret:     h.cfg.RelaySecret,
		SchemaID:        binding.SchemaID,
		AccountID:       accountID,
		UpstreamURL:     upstreamURL,
		Credential:      credential,
		ClientPath:      clientPath,
		InboundEndpoint: c.Request.URL.EscapedPath(),
		Protocol:        protocol,
		APIRevision:     c.GetHeader("Api-Revision"),
		Body:            body,
		ContentType:     contentType,
		UpstreamModel:   upstreamModel,
		RequestedModel:  model,
		UserID:          subject.UserID,
		KeyID:           apiKey.ID,
		GroupID:         gid,
		IdempotencyKey:  c.GetHeader("X-Idempotency-Key"),
		ReservationID:   reservationID,

		CreativeReferences: references,
		CreativeOperation:  operation,
	})
	if monitored != nil {
		switch {
		case err != nil || resp.StatusCode >= 400 || gjson.GetBytes(resp.Body, "duplicated").Bool():
			monitored.Finish(ctx, nil, nil)
		case resp.StatusCode != http.StatusAccepted:
			monitored.Finish(ctx, &service.OpenAIForwardResult{}, nil)
		}
	}
	if err != nil {
		h.transportFailure(c, "submitting media request", "", err)
		return
	}
	if resp.StatusCode >= 400 {
		if attempt, _ := ctx.Value(creativeAttemptKey{}).(*creativeAttempt); attempt != nil {
			// A conflicting idempotency key or a transport failure may still point at an existing task.
			switch resp.StatusCode {
			case 400, 401, 403, 404, 413, 415, 422, 429:
				attempt.rejected = true
			}
			if resp.StatusCode == 503 {
				switch gjson.GetBytes(resp.Body, "error.type").String() {
				case "storage_restart_pending", "relay_disabled", "memory_busy":
					attempt.rejected = true
				}
			}
		}
		reservation.Release()
		copyMediaTaskQueryHeaders(c, resp.Header)
		h.directMediaError(c, resp.StatusCode, resp.Body, "")
		return
	}
	// Old media services and duplicate submissions do not own this request's hold.
	if resp.StatusCode != http.StatusAccepted {
		defer reservation.Release()
	} else if resp.Header.Get(mediahub.HeaderReservationID) != reservationID {
		reservation.Release()
	}
	if resp.StatusCode == http.StatusAccepted {
		var accepted map[string]any
		if json.Unmarshal(resp.Body, &accepted) == nil {
			if accepted["duplicated"] == true {
				// An older relay may not identify the original account.
				c.Set(opsAccountIDKey, int64(0))
			}
			if taskID, ok := accepted["task_id"].(string); ok && taskID != "" {
				accepted["poll_url"] = "/media/tasks/" + taskID
				resp.Body, _ = json.Marshal(accepted)
			}
		}
	}

	// 同步路径:mediad 在 2xx 响应头带 usage,直接结算。Ctx 携带请求上下文,
	// 使在途预留与扣费原子抵扣;结算经 worker pool 提交(强制不丢弃),不阻塞响应。
	if resp.Usage != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		req := mediahub.SettleRequest{
			InboundEndpoint:  c.Request.URL.EscapedPath(),
			UpstreamEndpoint: resp.Header.Get("X-Media-Upstream-Endpoint"),
			RequestID:        fmt.Sprintf("media_sync_%d_%d", apiKey.ID, time.Now().UnixNano()),
			AccountID:        accountID,
			APIKeyID:         apiKey.ID,
			UserID:           subject.UserID,
			GroupID:          gid,
			Model:            model,
			Usage:            resp.Usage,
			Status:           "succeeded",
			Duration:         time.Since(started),
			Ctx:              c.Request.Context(),
		}
		if resp.Usage.Unit == mediahub.UnitImage {
			n := estimate.Units
			if estimate.Kind != service.InflightEstimateImage {
				n = service.RequestedImageCount(metadata)
			}
			req.Parameters = map[string]any{"n": n}
		}
		if h.oai != nil && resp.StatusCode != http.StatusAccepted {
			spec := service.ImageGenerationSpec(routeSize, estimate.Units)
			if estimate.Kind == service.InflightEstimateVideo {
				spec = service.VideoGenerationSpec(estimate.VideoResolution, estimate.VideoDurationSeconds)
			}
			h.oai.apiKeyService.RecordMediaOutcome(req.Ctx, gid, model, req.RequestID, service.MediaOutcome{Success: true, Spec: spec, Millis: req.Duration.Milliseconds()})
		}
		if err := h.billingSink.Settle(req); err != nil {
			// 构建结算任务失败(而非计费本身):记录以便对账兜底。
			logger.L().Error("mediahub sync settle failed", zap.Error(err))
		}
	}

	copyMediaTaskQueryHeaders(c, resp.Header)
	contentType = resp.Header.Get("Content-Type")
	if c.GetString(mediaProtocolKey) != "" {
		h.finishStandard(c, resp, metadata, subject.UserID, apiKey.ID, gid)
		return
	}
	if contentType == "" {
		contentType = "application/json"
	}
	c.Data(resp.StatusCode, contentType, resp.Body)
}

// taskStatus 转发任务状态查询(GET,无 body;不冻结——取回已付费结果不设卡)。
func (h *MediaHubRelayHandler) taskStatus(c *gin.Context, userID, keyID, groupID int64, taskID string) {
	if taskID == "" || strings.ContainsAny(taskID, "/\\") {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"type": "invalid_request_error", "message": "invalid task id"}})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	resp, err := mediahub.ForwardTaskStatus(ctx, h.client, mediahub.ForwardInput{
		MediadBaseURL: h.cfg.MediadBaseURL,
		RelaySecret:   h.cfg.RelaySecret,
		UserID:        userID,
		KeyID:         keyID,
		GroupID:       groupID,
		ClientQuery:   "status",
	}, taskID)
	if err != nil {
		h.transportFailure(c, "querying media task", taskID, err)
		return
	}
	copyMediaTaskQueryHeaders(c, resp.Header)
	var state map[string]any
	if resp.StatusCode == http.StatusNotFound && h.deletedTaskResponse(c, userID, taskID) {
		return
	}
	if resp.StatusCode >= 400 {
		h.queryMediaError(c, ctx, mediahub.ForwardInput{MediadBaseURL: h.cfg.MediadBaseURL, RelaySecret: h.cfg.RelaySecret, UserID: userID, KeyID: keyID, GroupID: groupID}, resp.StatusCode, resp.Body, taskID)
		return
	}
	if json.Unmarshal(resp.Body, &state) == nil {
		status, _ := state["status"].(string)
		if mediaTaskFailed(status) {
			h.writeTaskFailure(c, ctx, mediahub.ForwardInput{MediadBaseURL: h.cfg.MediadBaseURL, RelaySecret: h.cfg.RelaySecret, UserID: userID, KeyID: keyID, GroupID: groupID}, taskID, resp.Body)
			return
		}
		if status == "succeeded" && state["files_acknowledged"] == true {
			c.JSON(http.StatusGone, gin.H{"task_id": taskID, "status": "deleted", "error": gin.H{"message": "media files have expired"}})
			return
		}
		if files, ok := state["files"].([]any); ok && len(files) > 0 {
			delete(state, "files")
			delete(state, "result")
			links, linkErr := h.links.List(ctx, userID, taskID)
			if linkErr != nil {
				c.JSON(503, gin.H{"error": gin.H{"message": "media download records unavailable"}})
				return
			}
			if len(links) == len(files) {
				state["result"] = gin.H{"files": links}
			} else {
				state["status"] = "processing"
			}
		}
		resp.Body, _ = json.Marshal(state)
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Data(resp.StatusCode, contentType, resp.Body)
}

// Main-site tombstones remain readable after media task GC.
func (h *MediaHubRelayHandler) deletedTaskResponse(c *gin.Context, userID int64, taskID string) bool {
	if h.links == nil {
		return false
	}
	links, err := h.links.List(c.Request.Context(), userID, taskID)
	if err != nil || len(links) == 0 {
		return false
	}
	for _, link := range links {
		if link.DeletedAt == nil {
			return false
		}
	}
	c.JSON(http.StatusGone, gin.H{"id": taskID, "task_id": taskID, "status": "deleted", "error": gin.H{"message": "media files have expired or been deleted"}})
	return true
}

// inflightEstimate 按绑定声明的口径构造冻结估算:
// image(默认,按张)/ video(按秒,duration 取自请求体)/ token。
func inflightEstimate(binding mediahub.Binding, model string, body []byte) service.InflightEstimateRequest {
	return mediaInflightEstimate(binding, model, body, mediaImageSize("", body))
}

// Keep provider-specific resolution fields separate from the billing estimate.
func mediaModelSize(binding mediahub.Binding, protocol string, body []byte, size string) string {
	if strings.EqualFold(strings.TrimSpace(binding.EstimateKind), "video") {
		return ""
	}
	if protocol == "grok_image" || (protocol == "" && size == "") {
		if resolution := gjson.GetBytes(body, "resolution").String(); resolution != "" {
			return resolution
		}
	}
	return size
}

func mediaImageSize(protocol string, body []byte) string {
	switch protocol {
	case "gemini":
		return service.GeminiImageSize(body)
	case "gemini_interactions":
		if size := gjson.GetBytes(body, "response_format.image_size").String(); size != "" {
			return size
		}
		return gjson.GetBytes(body, "generation_config.image_config.image_size").String()
	case "":
		if size := gjson.GetBytes(body, "size").String(); size != "" {
			return size
		}
		if size := service.GeminiImageSize(body); size != "" {
			return size
		}
		return gjson.GetBytes(body, "response_format.image_size").String()
	default:
		return gjson.GetBytes(body, "size").String()
	}
}

func mediaInflightEstimate(binding mediahub.Binding, model string, body []byte, size string) service.InflightEstimateRequest {
	switch strings.ToLower(strings.TrimSpace(binding.EstimateKind)) {
	case "video":
		duration := int(math.Ceil(gjson.GetBytes(body, "duration").Float()))
		return service.InflightEstimateRequest{
			Model: model, Kind: service.InflightEstimateVideo,
			Units: 1, VideoDurationSeconds: duration, VideoResolution: gjson.GetBytes(body, "resolution").String(),
		}
	case "token":
		return service.InflightEstimateRequest{
			Model: model, Kind: service.InflightEstimateToken,
			BodyBytes: len(body), MaxTokens: 1,
		}
	default:
		units := service.RequestedImageCount(body)
		return service.InflightEstimateRequest{Model: model, Kind: service.InflightEstimateImage, Units: units, ImageSize: size}
	}
}

// serveFiles returns only database metadata or redirects to the media-service download URL.
func (h *MediaHubRelayHandler) serveFiles(c *gin.Context, userID int64, path string) {
	if c.Request.Method != http.MethodGet {
		c.JSON(405, gin.H{"error": gin.H{"message": "GET required; files are stored by the media service"}})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	seg := strings.Split(strings.Trim(path, "/"), "/")
	if len(seg) == 0 || seg[0] != "files" {
		c.Status(404)
		return
	}
	if len(seg) == 1 {
		records, err := h.links.List(ctx, userID, "")
		if err != nil {
			c.JSON(503, gin.H{"error": gin.H{"message": "media download records unavailable"}})
			return
		}
		c.JSON(200, gin.H{"object": "list", "data": records})
		return
	}
	if len(seg) > 3 || (len(seg) == 3 && seg[2] != "content") {
		c.Status(404)
		return
	}
	record, err := h.links.Get(ctx, userID, seg[1])
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			c.JSON(503, gin.H{"error": gin.H{"message": "media download records unavailable"}})
			return
		}
		c.JSON(404, gin.H{"error": gin.H{"message": "file not found"}})
		return
	}
	if len(seg) == 3 {
		c.Header("Cache-Control", "private, no-store")
		if record.DeletedAt != nil {
			c.JSON(http.StatusGone, gin.H{"error": gin.H{"message": "media file has expired or been deleted"}, "status": "deleted", "deleted_at": record.DeletedAt, "delete_reason": record.DeleteReason})
			return
		}
		c.Redirect(http.StatusTemporaryRedirect, record.DownloadURL)
		return
	}
	c.JSON(200, record)
}

// SettleCallback 是 mediad 终态回调入口:POST /internal/media/settle。
func (h *MediaHubRelayHandler) SettleCallback(c *gin.Context) {
	h.settle.ServeHTTP(c.Writer, c.Request)
}

func (h *MediaHubRelayHandler) resolveAccount(ctx context.Context, groupID int64, model string) *service.Account {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	gid := groupID
	account, err := h.selectAccount(ctx, &gid, model)
	if err != nil || account == nil {
		logger.L().Warn("mediahub: select account failed",
			zap.Int64("group_id", groupID), zap.String("model", model), zap.Error(err))
		return nil
	}
	return account
}

func (h *MediaHubRelayHandler) resolveUpstream(ctx context.Context, groupID int64, model, imageSize string) (int64, string, string, string) {
	return mediaAccountTarget(h.accountResolver(ctx, groupID, model), model, imageSize)
}
func mediaAccountTarget(account *service.Account, model, imageSize string) (int64, string, string, string) {
	if account == nil {
		return 0, "", "", ""
	}
	return account.ID, account.MediaRelayBaseURL(), account.GetCredential("api_key"), account.GetMappedImageModel(model, imageSize)
}

func (h *MediaHubRelayHandler) selectAccount(ctx context.Context, groupID *int64, model string) (*service.Account, error) {
	if h.accounts != nil && groupID != nil {
		group, err := h.accounts.ResolveGroupByID(ctx, *groupID)
		if err != nil {
			return nil, err
		}
		if group != nil && group.Platform == service.PlatformGemini {
			return h.accounts.SelectAccountForModel(ctx, groupID, "", model)
		}
		if group != nil && group.Platform == service.PlatformGrok {
			return h.oai.gatewayService.SelectGrokMediaAccount(ctx, groupID, model)
		}
	}
	return h.oai.gatewayService.SelectAccountForModel(ctx, groupID, "", model)
}

// mediaHubBillingSink 把 SDK 的结算请求翻译成核心 RecordUsage 调用。
// 价格和扣费只在主站执行；second 复用已有的视频计费字段。
type mediaHubBillingSink struct {
	h *MediaHubRelayHandler
}

// Settle 实现 mediahub.SettlementSink。
func (s *mediaHubBillingSink) Settle(req mediahub.SettleRequest) error {
	if req.Status != "succeeded" {
		return nil
	}
	if req.Usage == nil || req.Usage.Quantity <= 0 {
		return errors.New("mediahub: successful result missing usage metadata for main-site billing")
	}
	result, err := mediaHubUsageResult(req)
	if err != nil {
		return err
	}
	// 计费上下文:同步路径携带请求 ctx(在途预留原子抵扣);回调路径用 Background。
	billingCtx := req.Ctx
	if billingCtx == nil {
		billingCtx = context.Background()
	}
	apiKey, err := s.h.oai.apiKeyService.MediaSettlementKey(billingCtx, req.APIKeyID, req.UserID, req.GroupID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrAPIKeyNotFound):
			return &mediahub.SettlementFailure{Reason: "owner", Err: err}
		case errors.Is(err, service.ErrGroupNotFound):
			return &mediahub.SettlementFailure{Reason: "originalGroup", Err: err}
		default:
			return fmt.Errorf("mediahub: load billing key %d for group %d: %w", req.APIKeyID, req.GroupID, err)
		}
	}
	account, err := s.h.settlementAccount(billingCtx, req.AccountID, req.GroupID, req.TaskID, req.LegacyAccountHash)
	if err != nil {
		return &mediahub.SettlementFailure{Reason: "connection", Err: fmt.Errorf("mediahub: load original account for task %s: %w", req.TaskID, err)}
	}

	endpoint := "/v1/images/generations"
	if req.Usage.Unit == mediahub.UnitSecond {
		endpoint = "/v1/videos/generations"
	}
	if account.Platform == service.PlatformGemini {
		endpoint = "/v1beta/models/" + req.Model + ":generateContent"
	}
	// 回调确认必须等实际入账成功，否则微服务无法知道主站还需重试。
	return s.h.oai.gatewayService.RecordUsage(billingCtx, &service.OpenAIRecordUsageInput{
		Result:           result,
		APIKey:           apiKey,
		User:             apiKey.User,
		Account:          account,
		InboundEndpoint:  mediaUsageEndpoint(req.InboundEndpoint, endpoint),
		UpstreamEndpoint: mediaUsageEndpoint(req.UpstreamEndpoint, endpoint),
		APIKeyService:    s.h.oai.apiKeyService,
	})
}

func mediaHubUsageResult(req mediahub.SettleRequest) (*service.OpenAIForwardResult, error) {
	result := &service.OpenAIForwardResult{RequestID: req.RequestID, Model: req.Model, BillingModel: req.Model, Duration: req.Duration}
	if req.Usage == nil {
		return result, nil
	}
	q := req.Usage.Quantity
	if math.IsNaN(q) || math.IsInf(q, 0) || q <= 0 || q > float64(math.MaxInt32) {
		return nil, errors.New("mediahub: invalid usage quantity")
	}
	switch req.Usage.Unit {
	case mediahub.UnitImage:
		if q != math.Trunc(q) {
			return nil, errors.New("mediahub: image count must be an integer")
		}
		result.ImageEndpoint = true
		result.ImageCount = int(q)
		// Async callbacks carry JSON numbers, multipart requests can carry strings.
		requested, _ := strconv.Atoi(fmt.Sprint(req.Parameters["n"]))
		result.RequestedImageCount = max(1, requested)
		result.ImageSize = "1K"
		if size, ok := req.Parameters["size"].(string); ok && size != "" {
			result.ImageSize = size
		}
	case mediahub.UnitToken:
		result.Usage = service.OpenAIUsage{OutputTokens: int(math.Ceil(q))}
	case mediahub.UnitSecond:
		result.VideoCount = 1
		result.VideoDurationSeconds = int(math.Ceil(q))
		if strings.HasPrefix(strings.TrimPrefix(strings.ToLower(req.Model), "jm-"), "happywan-") {
			result.VideoBillingSeconds = q
			if total := req.Usage.VideoTotalSeconds; total > 0 && total <= math.MaxInt32 {
				result.VideoBillingSeconds = total
			}
		}
		resolution, _ := req.Parameters["resolution"].(string)
		if value, ok := req.Result["resolution"].(string); ok && value != "" {
			resolution = value
		}
		if req.Manual && resolution == "" {
			for _, part := range strings.Split(req.Model, "-") {
				if value, ok := service.LookupVideoBillingResolution(part); ok {
					resolution = value
					break
				}
			}
		}
		result.VideoResolution = service.NormalizeVideoBillingResolutionOrDefault(resolution)
	default:
		return nil, fmt.Errorf("mediahub: unsupported billing unit %q", req.Usage.Unit)
	}
	return result, nil
}

// Older media callbacks have no path; retain their historical billing label.
func mediaUsageEndpoint(path, fallback string) string {
	if len(path) == 0 || len(path) > 128 || path[0] != '/' || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#\r\n\x00") {
		return fallback
	}
	return path
}
