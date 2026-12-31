package mediahub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lotteryd/api/events"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SettleCallbackSecretProvider 返回用于校验 mediad 回调签名的密钥。
// 与注册到 mediad 的 callback_secret 一致;返回空表示回调功能关闭。
type SettleCallbackSecretProvider func() string

// SettlementSink 是核心计费系统的接缝:handler 包内的桥实现它,
// mediad 的回调与同步 usage 头都汇聚到这里。
type SettlementSink interface {
	Settle(req SettleRequest) error
}

// NoopSink 只记日志不扣费,供测试与未接线部署使用。
type NoopSink struct{}

// Settle 实现 SettlementSink(空操作)。
func (NoopSink) Settle(SettleRequest) error { return nil }

// settleEvent 是 mediad 终态回调的 body(契约见 mediad/README.md)。
type settleEvent struct {
	ReceivedAt        time.Time         `json:"received_at"`
	URLs              []string          `json:"urls"`
	MonitorAttempt    string            `json:"monitor_attempt,omitempty"`
	VideoSources      map[string]string `json:"video_sources"`
	Manual            bool              `json:"manual"`
	CreativeOperation string            `json:"creative_operation"`
	CreativeLookup    string            `json:"creative_lookup"`
	ResponseStatus    int               `json:"response_status"`
	InboundEndpoint   string            `json:"inbound_endpoint"`
	UpstreamEndpoint  string            `json:"upstream_endpoint"`
	Event             string            `json:"event"`
	TaskID            string            `json:"task_id"`
	ReservationID     string            `json:"reservation_id,omitempty"`
	UpstreamTaskID    string            `json:"upstream_task_id"`
	SchemaID          string            `json:"schema_id"`
	Model             string            `json:"model"`
	UserID            string            `json:"user_id"`
	KeyID             string            `json:"key_id"`
	GroupID           string            `json:"group_id"`
	AccountID         int64             `json:"account_id"`
	LegacyAccountHash string            `json:"legacy_account_fingerprint"`
	Status            string            `json:"status"`
	Usage             *Usage            `json:"usage"`
	Result            map[string]any    `json:"result"`
	ErrorMessage      string            `json:"error_message"`
	CreatedAt         string            `json:"created_at"`
	CompletedAt       string            `json:"completed_at"`
	Files             []ResultFile      `json:"files"`
	Parameters        map[string]any    `json:"parameters"`
}

// SettleServer 处理 mediad 的终态回调:
// 验签(HMAC,与注册的 callback_secret 一致)→ 幂等 → 交给 Sink 结算。
type SettleServer struct {
	Notify       func(context.Context, TaskNotification) error
	ArchiveLinks *ResultLinkStore
	VideoArchive func(context.Context, VideoArchiveRequest) (any, error)
	secret       SettleCallbackSecretProvider
	sink         SettlementSink
	deletions    FileDeletionSink
	dedupTTL     time.Duration

	mu         sync.Mutex
	seen       map[string]time.Time
	processing map[string]bool
	login      func(format string, args ...any) // 可注入日志;nil 用静默
}

// SetFileDeletionSink must be called before serving callbacks.
func (s *SettleServer) SetFileDeletionSink(sink FileDeletionSink) { s.deletions = sink }

// NewSettleServer 创建回调处理服务。dedupTTL 为幂等记忆窗口(默认 24h)。
func NewSettleServer(secret SettleCallbackSecretProvider, sink SettlementSink, dedupTTL time.Duration) *SettleServer {
	if dedupTTL <= 0 {
		dedupTTL = 24 * time.Hour
	}
	return &SettleServer{
		secret:     secret,
		sink:       sink,
		dedupTTL:   dedupTTL,
		seen:       map[string]time.Time{},
		processing: map[string]bool{},
	}
}

func (s *SettleServer) logf(format string, args ...any) {
	if s.login != nil {
		s.login(format, args...)
	}
}

// ServeHTTP 实现 http.Handler。响应语义:任何 2xx 表示已确认
// (含 already_settled);非 2xx 触发 mediad 侧重试。
func (s *SettleServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	secret := s.secret()
	if strings.TrimSpace(secret) == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "settle callback disabled"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "read body failed"})
		return
	}
	if err := Verify(secret, r.Header.Get(HeaderTimestamp), r.Method, r.URL.Path, body,
		r.Header.Get(HeaderSignature), time.Now()); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid signature"})
		return
	}
	if r.Header.Get(HeaderEvent) == "gameplay.event" {
		s.receiveGameplay(w, body)
		return
	}

	var ev settleEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid callback payload"})
		return
	}
	if ev.Event == "task.notification" {
		s.receiveNotification(w, r, ev, body)
		return
	}
	if ev.Event == "callback.test" {
		writeJSON(w, 200, map[string]any{"received": true})
		return
	}
	if ev.Event == "video.archive" {
		var in VideoArchiveRequest
		if json.Unmarshal(body, &in) != nil || !safeTaskID.MatchString(in.TaskID) || !safeResultID.MatchString(in.FileID) || in.UserID <= 0 {
			writeJSON(w, 400, map[string]string{"error": "invalid archive request"})
			return
		}
		if s.VideoArchive == nil {
			writeJSON(w, 503, map[string]string{"error": "archive unavailable"})
			return
		}
		out, err := s.VideoArchive(r.Context(), in)
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "archive unavailable"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, out)
		return
	}
	if ev.Event == "files.deleted" {
		var deletion FileDeletionEvent
		if err := json.Unmarshal(body, &deletion); err != nil {
			writeJSON(w, 400, map[string]any{"error": "invalid file deletion event"})
			return
		}
		if s.deletions == nil {
			writeJSON(w, 503, map[string]any{"error": "file deletion storage unavailable"})
			return
		}
		if err := s.deletions.MarkDeleted(r.Context(), deletion); err != nil {
			s.logf("[mediahub] file deletion failed task=%s: %v", deletion.TaskID, err)
			writeJSON(w, 503, map[string]any{"error": "file deletion update failed"})
			return
		}
		events.Publish("media.cleaned", parseID(deletion.UserID), deletion.EventID, map[string]string{"source_id": deletion.TaskID, "api_key_id": deletion.KeyID, "reason": deletion.Reason, "count": events.S(len(deletion.FileIDs))})
		writeJSON(w, 200, map[string]any{"files_deleted": true, "event_id": deletion.EventID})
		return
	}
	if ev.Event != "" && ev.Event != "task.completed" {
		writeJSON(w, 400, map[string]any{"error": "unknown callback event"})
		return
	}
	if strings.TrimSpace(ev.TaskID) == "" || (ev.Status != "succeeded" && ev.Status != "failed") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid callback payload"})
		return
	}

	// A failure releases the reservation but does not settle a later verified success.
	key := ev.TaskID + ":" + ev.Status
	s.mu.Lock()
	s.gcLocked()
	if s.processing[ev.TaskID] {
		s.mu.Unlock()
		writeJSON(w, 409, map[string]any{"error": "task processing"})
		return
	}
	_, succeeded := s.seen[ev.TaskID+":succeeded"]
	_, failed := s.seen[ev.TaskID+":failed"]
	if succeeded || (failed && !(ev.Manual && ev.Status == "succeeded")) {
		s.mu.Unlock()
		// A lost acknowledgement can leave a ready record pointing at the provider.
		// Update only its links, without running the billing sink again.
		if succeeded && ev.Status == "succeeded" && len(ev.VideoSources) > 0 && s.ArchiveLinks != nil {
			if err := s.ArchiveLinks.Prepare(r.Context(), SettleRequest{TaskID: ev.TaskID, Model: ev.Model, UserID: parseID(ev.UserID), APIKeyID: parseID(ev.KeyID), VideoSources: ev.VideoSources, Files: ev.Files}, ""); err != nil {
				writeJSON(w, 500, map[string]string{"reason": "register"})
				return
			}
		}
		writeJSON(w, 200, map[string]any{"already_settled": true})
		return
	}
	s.processing[ev.TaskID] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.processing, ev.TaskID); s.mu.Unlock() }()

	req := SettleRequest{
		MonitorAttempt:    ev.MonitorAttempt,
		VideoSources:      ev.VideoSources,
		Manual:            ev.Manual,
		CreativeOperation: ev.CreativeOperation,
		CreativeLookup:    ev.CreativeLookup,
		ResponseStatus:    ev.ResponseStatus,
		ErrorMessage:      ev.ErrorMessage,
		TaskID:            ev.TaskID,
		ReservationID:     ev.ReservationID,
		RequestID:         "media_task_settle:" + ev.TaskID,
		UserID:            parseID(ev.UserID),
		APIKeyID:          parseID(ev.KeyID),
		GroupID:           parseID(ev.GroupID),
		AccountID:         ev.AccountID,
		LegacyAccountHash: ev.LegacyAccountHash,
		Model:             ev.Model,
		InboundEndpoint:   ev.InboundEndpoint,
		UpstreamEndpoint:  ev.UpstreamEndpoint,
		Usage:             ev.Usage,
		Status:            ev.Status,
		Result:            ev.Result,
		Files:             ev.Files,
		Parameters:        ev.Parameters,
		Ctx:               r.Context(),
	}
	created, createdErr := time.Parse(time.RFC3339Nano, ev.CreatedAt)
	completed, completedErr := time.Parse(time.RFC3339Nano, ev.CompletedAt)
	if createdErr == nil && completedErr == nil && completed.After(created) {
		req.Duration = completed.Sub(created)
	}
	if err := s.sink.Settle(req); err != nil {
		s.logf("[mediahub] settle failed task=%s: %v", ev.TaskID, err)
		// Repeating the same callback cannot restore a missing key or group.
		status := http.StatusInternalServerError
		reason := "billing"
		var failure *SettlementFailure
		if errors.As(err, &failure) {
			reason = failure.Reason
			if reason == "owner" || reason == "originalGroup" {
				status = http.StatusUnprocessableEntity
			}
		}
		writeJSON(w, status, map[string]any{"error": "settle failed", "reason": reason})
		return
	}
	s.markProcessed(key)
	writeJSON(w, http.StatusOK, map[string]any{"settled": true})
}

// Only the stage name is returned to mediad. Never forward internal errors or credentials.
type SettlementFailure struct {
	Reason string
	Err    error
}

func (e *SettlementFailure) Error() string { return e.Err.Error() }
func (e *SettlementFailure) Unwrap() error { return e.Err }

// Only authenticated media lifecycle snapshots are forwarded; task.completed keeps its billing semantics.
func (s *SettleServer) receiveGameplay(w http.ResponseWriter, body []byte) {
	if len(body) > 64<<10 {
		writeJSON(w, 400, map[string]any{"error": "event too large"})
		return
	}
	var e events.Event
	if json.Unmarshal(body, &e) != nil || e.Source != "mediad" || e.UserID <= 0 || e.ID == "" || len(e.ID) > 320 || len(e.Reference) > 240 || e.OccurredAt.IsZero() || e.OccurredAt.After(time.Now().Add(5*time.Minute)) {
		writeJSON(w, 400, map[string]any{"error": "invalid media event"})
		return
	}
	switch e.Type {
	case "media.created", "media.started", "media.succeeded", "media.failed", "media.recovery_required", "media.files_saved", "media.files_failed", "media.downloaded", "media.deleted", "media.cleaned":
	default:
		writeJSON(w, 400, map[string]any{"error": "unsupported media event"})
		return
	}
	data := map[string]string{}
	for _, key := range []string{"source_id", "api_key_id", "group_id", "model", "status", "image_count", "duration_ms", "quantity", "reason"} {
		if value := e.Data[key]; len(value) <= 1024 {
			data[key] = value
		}
	}
	e.Data = data
	events.Emit(e)
	writeJSON(w, 200, map[string]any{"received": true})
}

func (s *SettleServer) markProcessed(taskID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[taskID] = time.Now()
}

func (s *SettleServer) gcLocked() {
	for k, ts := range s.seen {
		if time.Since(ts) > s.dedupTTL {
			delete(s.seen, k)
		}
	}
}

func parseID(s string) int64 {
	var v int64
	_, _ = fmt.Sscanf(strings.TrimSpace(s), "%d", &v)
	return v
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
