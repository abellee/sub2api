package relay

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"mediad/internal/config"
)

// Task 是异步任务在媒体服务侧的注册记录。
// 生命周期:创建(processing)→ 轮询至终态(succeeded/failed)
// → 回调 sub2api(confirmed)→ TTL 回收。
// interrupted 表示持久化恢复时缺少凭证、无法继续轮询的任务。
type Task struct {
	Video             *videoWatch             `json:"shouling,omitempty"`
	MonitorAttempt    string                  `json:"monitor_attempt,omitempty"`
	VideoArchives     map[string]videoArchive `json:"video_archives,omitempty"`
	ArchiveError      string                  `json:"archive_error,omitempty"`
	ManualSettlement  *manualSettlement       `json:"manual_settlement,omitempty"`
	DurationSource    string                  `json:"duration_source,omitempty"`
	CreativeOperation string                  `json:"creative_operation,omitempty"`
	RequestData       *payloadRef             `json:"request_data,omitempty"`
	ResponseData      *payloadRef             `json:"response_data,omitempty"`
	ResultData        *payloadRef             `json:"result_data,omitempty"`
	ResponseSummary   []byte                  `json:"response_summary,omitempty"`
	RecoveryAt        *time.Time              `json:"recovery_at,omitempty"`
	// Keep submission errors separate from later queries. A dash means no archived response.
	CreateErrorArchive string `json:"create_error_archive,omitempty"`
	ErrorArchive       string `json:"error_archive,omitempty"`

	PrivateCause      string           `json:"private_cause,omitempty"`
	InboundEndpoint   string           `json:"inbound_endpoint,omitempty"`
	UpstreamEndpoint  string           `json:"upstream_endpoint,omitempty"`
	DeletedFileIDs    []string         `json:"deleted_file_ids,omitempty"`
	DownloadToken     string           `json:"download_token,omitempty"`
	Schema            *Schema          `json:"schema,omitempty"`
	Request           *UpstreamRequest `json:"request,omitempty"`
	Response          []byte           `json:"response,omitempty"`
	ResponseStatus    int              `json:"response_status,omitempty"`
	Parameters        map[string]any   `json:"parameters,omitempty"`
	Files             []ResultFile     `json:"files,omitempty"`
	FilesAcknowledged bool             `json:"files_acknowledged"`
	FilesDeletedAt    *time.Time       `json:"files_deleted_at,omitempty"`
	Fingerprint       string           `json:"fingerprint,omitempty"`
	PollStartedAt     time.Time        `json:"poll_started_at,omitempty"`
	ID                string           `json:"id"`
	QueryByTaskID     bool             `json:"query_by_task_id,omitempty"`
	UpstreamTaskID    string           `json:"upstream_task_id"`
	SchemaID          string           `json:"schema_id"`
	SchemaVersion     int              `json:"schema_version"`
	Model             string           `json:"model,omitempty"`
	UserID            string           `json:"user_id"`
	KeyID             string           `json:"key_id"`
	GroupID           string           `json:"group_id,omitempty"`
	AccountID         int64            `json:"account_id,omitempty"`
	UpstreamURL       string           `json:"upstream_url"`
	Credential        string           `json:"credential,omitempty"` // 仅内存/按配置持久化;永不写日志
	Status            string           `json:"status"`               // processing|succeeded|failed|interrupted
	Progress          *float64         `json:"progress,omitempty"`
	Usage             *Usage           `json:"usage,omitempty"`
	Result            map[string]any   `json:"result,omitempty"`
	ErrorMessage      string           `json:"error_message,omitempty"`
	ErrorCode         string           `json:"error_code,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
	CompletedAt       *time.Time       `json:"completed_at,omitempty"`
	// CallbackState: pending(待回调)| confirmed(已确认)| exhausted(重试耗尽)| disabled(未配置/被禁用)
	CallbackState     string     `json:"callback_state"`
	CallbackAttempts  int        `json:"callback_attempts"`
	LastCallbackAt    *time.Time `json:"last_callback_at,omitempty"`
	LastCallbackError string     `json:"last_callback_error,omitempty"`
	IdempotencyKey    string     `json:"idempotency_key,omitempty"`
	ReservationID     string     `json:"reservation_id,omitempty"`
}

// Usage 是一次成功生成的计费用量。价格换算在 sub2api 侧。
type Usage struct {
	Quantity float64 `json:"quantity"`
	Unit     string  `json:"unit"`
	// Keep the generated duration in Quantity for video metadata.
	VideoTotalSeconds float64 `json:"video_total_seconds,omitempty"`
}

// 终态与回调状态常量。
const (
	StatusProcessing       = "processing"
	StatusQueued           = "queued"
	StatusSubmitting       = "submitting"
	StatusDownloading      = "downloading"
	StatusRecoveryRequired = "recovery_required"
	StatusSucceeded        = "succeeded"
	StatusFailed           = "failed"
	StatusInterrupted      = "interrupted"

	CallbackPending   = "pending"
	CallbackConfirmed = "confirmed"
	CallbackExhausted = "exhausted"
	CallbackDisabled  = "disabled"
)

// Store 是任务注册表接口。v1 提供内存实现 + 文件快照;
// 多实例部署时按同一接口替换为 Redis 实现。
type Store interface {
	Create(task *Task) error
	Get(id string) (*Task, bool)
	Update(task *Task) error
	FindByIdempotencyKey(key string) (*Task, bool)
	// ListPending 返回已到终态但回调未确认的任务(对账用)。
	ListPending() []*Task
	// ListProcessing 返回仍在轮询中的任务(重启恢复用)。
	ListProcessing() []*Task
	Delete(id string) error
}

// MemoryStore 是 Store 的内存实现。onDirty 在每次变更后触发,
// 供服务层做防抖快照持久化。
type MemoryStore struct {
	settings  *config.SettingsStore
	upstream  *upstreamIndex
	mu        sync.RWMutex
	tasks     map[string]*Task
	history   imageHistory
	libraries map[string]*libraryFeed
	onDirty   func()
	root      string
	deletions *deletionQueue
	downloads map[string]map[string]*downloadProtection
	gameplay  func(gameplayEvent)
}

// NewMemoryStore 创建内存任务表。
func NewMemoryStore(onDirty func()) *MemoryStore {
	if onDirty == nil {
		onDirty = func() {}
	}
	return &MemoryStore{
		tasks: map[string]*Task{}, onDirty: onDirty,
		libraries: make(map[string]*libraryFeed),
		deletions: &deletionQueue{items: map[string]deletionNotice{}},
		downloads: map[string]map[string]*downloadProtection{},
	}
}

func (s *MemoryStore) Create(task *Task) error {
	s.mu.Lock()
	var notifications []gameplayEvent
	sink := s.gameplay
	defer func() {
		s.mu.Unlock()
		if sink != nil {
			for _, e := range notifications {
				sink(e)
			}
		}
	}()
	if _, archived := s.history.byID[task.ID]; archived || s.tasks[task.ID] != nil {
		return fmt.Errorf("task already exists")
	}
	task.releaseCompletedRequest()
	if err := s.persist(task); err != nil {
		return err
	}
	s.tasks[task.ID] = cloneTask(task)
	s.notifyLibrary(task)
	s.onDirty()
	if sink != nil {
		notifications = taskGameplayChanges(nil, task)
	}
	return nil
}

func (s *MemoryStore) Get(id string) (*Task, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if t := s.tasks[id]; t != nil {
		return cloneTask(t), true
	}
	t, _ := s.lookupLocked(id)
	return t, t != nil
}

// Public status and downloads do not need to copy saved prompts, credentials or image bodies.
func (s *MemoryStore) PublicTask(id string) (*Task, bool) {
	t, _ := s.snapshot(id)
	if t == nil {
		return nil, false
	}
	return &Task{ID: t.ID, Status: t.Status, Progress: t.Progress, CallbackState: t.CallbackState, CreatedAt: t.CreatedAt,
		VideoArchives:    t.VideoArchives,
		ManualSettlement: t.ManualSettlement, LastCallbackAt: t.LastCallbackAt,
		UserID: t.UserID, KeyID: t.KeyID, GroupID: t.GroupID, Model: t.Model, FilesDeletedAt: t.FilesDeletedAt,
		ErrorMessage: t.ErrorMessage, ErrorCode: t.ErrorCode, FilesAcknowledged: t.FilesAcknowledged, DownloadToken: t.DownloadToken,
		Files: append([]ResultFile(nil), t.Files...)}, true
}

func (t *Task) progress() *float64 {
	if t.Status == StatusSucceeded {
		return new(100.0)
	}
	return t.Progress
}

func (s *MemoryStore) Update(task *Task) error {
	return s.update(task, false)
}

// Only a verified provider result may reopen a failed task whose files were cleared.
func (s *MemoryStore) update(task *Task, reopen bool) error {
	s.mu.Lock()
	var notifications []gameplayEvent
	sink := s.gameplay
	defer func() {
		s.mu.Unlock()
		if sink != nil {
			for _, e := range notifications {
				sink(e)
			}
		}
	}()
	previous, err := s.lookupLocked(task.ID)
	if err != nil {
		return err
	}
	if reopen {
		if previous == nil || !canRecheck(previous) || task.Status != StatusDownloading || len(previous.DeletedFileIDs) != 0 {
			return errTaskExpired
		}
	} else if prev := previous; prev != nil {
		// A notification can arrive during submission, a query or file staging.
		if prev.Video != nil && task.Video != nil {
			if task.Status == StatusSubmitting && task.Video.Retried && !prev.Video.Retried && prev.Video.Inbox.Status != "" {
				return fmt.Errorf("provider event arrived before retry")
			}
			task.Video.Inbox = prev.Video.Inbox
			if task.Video.pending() {
				task.Video.FinalChecked = false
			}
		}
		if prev.ErrorCode == "recovery_expired" && task.ErrorCode != "recovery_expired" {
			return errTaskExpired
		}
		if len(prev.DeletedFileIDs) > 0 {
			task.DeletedFileIDs = slices.Clone(prev.DeletedFileIDs)
			task.Files = slices.DeleteFunc(task.Files, func(f ResultFile) bool { return slices.Contains(task.DeletedFileIDs, f.ID) })
			task.Response, task.Result = nil, nil
			task.ResponseData, task.ResultData = nil, nil
			task.ResponseSummary = nil
		}
		if prev.FilesAcknowledged {
			task.FilesAcknowledged = true
			task.FilesDeletedAt = prev.FilesDeletedAt
			if !task.stagingFailed() {
				task.Response = nil
				task.ResponseData = nil
				task.ResponseSummary = nil
			}
			task.Result = nil
			task.ResultData = nil
		}
	}
	task.releaseCompletedRequest()
	if err := s.persist(task); err != nil {
		return err
	}
	s.history.remove(task.ID)
	s.tasks[task.ID] = cloneTask(task)
	if previous == nil {
		s.notifyLibrary(task)
	}
	s.onDirty()
	if sink != nil {
		notifications = taskGameplayChanges(previous, task)
	}
	return nil
}

func (s *MemoryStore) AcknowledgeFiles(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, err := s.lookupLocked(id)
	if err != nil {
		return err
	}
	task := cloneTask(prev)
	if task == nil {
		return os.ErrNotExist
	}
	task.FilesAcknowledged = true
	if err := s.persist(task); err != nil {
		return err
	}
	s.history.remove(id)
	s.tasks[id] = task
	return nil
}

func (s *MemoryStore) FindByIdempotencyKey(key string) (*Task, bool) {
	t, _ := s.lookupKey(key)
	return t, t != nil
}

// A read error must not turn a duplicate into another upstream submission.
func (s *MemoryStore) lookupKey(key string) (*Task, error) {
	if key == "" {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if id, ok := s.history.byKey[key]; ok {
		return s.lookupLocked(id)
	}
	for _, t := range s.tasks {
		if t.IdempotencyKey == key {
			return cloneTask(t), nil
		}
	}
	return nil, nil
}

func (s *MemoryStore) ListPending() []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Task
	for _, t := range s.tasks {
		if (t.Status == StatusSucceeded || t.Status == StatusFailed) &&
			t.CallbackState != CallbackConfirmed {
			out = append(out, cloneTask(t))
		}
	}
	return out
}

func (s *MemoryStore) ListProcessing() []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Task
	for _, t := range s.tasks {
		if t.Status == StatusProcessing || t.Status == StatusQueued || t.Status == StatusSubmitting || t.Status == StatusDownloading {
			out = append(out, cloneTask(t))
		}
	}
	return out
}

func (s *MemoryStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taskDownloadProtected(id) {
		return errDownloadProtected
	}
	if s.root != "" {
		if err := os.Remove(filepath.Join(s.root, id+".json")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if s.root != "" {
		_ = os.RemoveAll(s.payloadDir(id))
	}
	delete(s.tasks, id)
	s.history.remove(id)
	s.onDirty()
	return nil
}

// GCFiles expires only terminal results already accepted by the main site.
func (s *MemoryStore) GCFiles(minutes int, root string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneDownloads()
	removed := 0
	for id, prev := range s.tasks {
		if s.taskDownloadProtected(id) {
			continue
		}
		if prev.CallbackState != CallbackConfirmed || prev.FilesDeletedAt != nil || prev.Status != StatusSucceeded || prev.CompletedAt == nil || (!prev.FilesAcknowledged && !s.deletions.hasRetentionTask(id) && (minutes <= 0 || time.Since(prev.accessStart(*prev.CompletedAt))/time.Minute < time.Duration(minutes))) {
			continue
		}
		// Never let a malformed persisted task turn cleanup into deletion outside the media directory.
		if root == "" || id == "" || id == "." || id == ".." || filepath.Base(id) != id {
			return removed, fmt.Errorf("invalid media cleanup path for task %q", id)
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return removed, fmt.Errorf("media storage root is unavailable")
		}
		ids := make([]string, 0, len(prev.Files))
		var kept []ResultFile
		for _, file := range prev.Files {
			if file.Remote && !prev.FilesAcknowledged {
				kept = append(kept, file)
				continue
			}
			ids = append(ids, file.ID)
		}
		// Remote mappings follow upstream expiry and do not retain media bytes.
		if len(ids) == 0 && len(kept) > 0 {
			continue
		}
		ev := newDeletionEvent(prev, ids, time.Now().UTC(), "retention_expired")
		if len(ids) > 0 {
			if err := s.deletions.put(ev, false); err != nil {
				return removed, err
			}
		}
		if len(kept) == 0 {
			if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
				return removed, err
			}
			s.upstream.removeTask(id)
		} else {
			for _, fileID := range ids {
				if !validFileID(fileID) {
					return removed, fmt.Errorf("invalid media file id")
				}
				for _, name := range []string{fileID, fileID + ".json"} {
					if err := os.Remove(filepath.Join(root, id, name)); err != nil && !os.IsNotExist(err) {
						return removed, err
					}
				}
			}
		}
		ev.DeletedAt = time.Now().UTC()
		if len(ids) > 0 {
			if err := s.deletions.put(ev, true); err != nil {
				return removed, err
			}
		}
		task := cloneTask(prev)
		task.FilesAcknowledged = len(kept) == 0
		if len(kept) == 0 {
			task.FilesDeletedAt = &ev.DeletedAt
		} else {
			task.Files = kept
			task.DeletedFileIDs = append(task.DeletedFileIDs, ids...)
		}
		// Raw upstream responses can also contain the expired image as base64.
		task.Response = nil
		task.ResponseData = nil
		task.ResponseSummary = nil
		task.Result = nil
		task.ResultData = nil
		if err := s.persist(task); err != nil {
			return removed, err
		}
		s.tasks[id] = task
		removed++
	}
	return removed, nil
}

func (s *MemoryStore) videoWindow() time.Duration {
	hours := config.DefaultVideoCallbackWaitHours
	if s.settings != nil {
		hours = s.settings.Active().VideoCallbackWaitHours
	}
	return time.Duration(hours) * time.Hour
}

// GC 清理完成时间超过 ttl 的任务。由服务层定时调用。
func (s *MemoryStore) GC(ttl time.Duration) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	videoWindow := s.videoWindow()
	for owner, feed := range s.libraries {
		if time.Since(feed.lastSeen) > 5*time.Minute {
			delete(s.libraries, owner)
		}
	}
	s.pruneDownloads()
	removed := 0
	now := time.Now()
	for id, t := range s.tasks {
		if s.indexImage(t, now) {
			delete(s.tasks, id)
			continue
		}
		// 未交给主站的结果不能因超时被清理。
		if t.Video != nil && t.Video.Subscribed && t.Status == StatusFailed && time.Since(t.CreatedAt) < videoWindow {
			continue
		}
		if t.CallbackState != CallbackConfirmed || !t.FilesAcknowledged || s.taskDownloadProtected(id) {
			continue
		}
		ref := t.CompletedAt
		if ref == nil {
			if t.Status == StatusProcessing || t.Status == StatusInterrupted {
				continue
			}
			ref = &t.CreatedAt
		}
		if time.Since(*ref) > ttl {
			if s.root != "" {
				if err := os.Remove(filepath.Join(s.root, id+".json")); err != nil && !os.IsNotExist(err) {
					continue
				}
			}
			if s.root != "" {
				_ = os.RemoveAll(s.payloadDir(id))
			}
			delete(s.tasks, id)
			removed++
		}
	}
	if removed > 0 {
		s.onDirty()
	}
	return removed
}

func cloneTask(t *Task) *Task {
	if t == nil {
		return nil
	}
	buf, err := json.Marshal(t)
	if err != nil {
		panic(err)
	}
	var cp Task
	if err := json.Unmarshal(buf, &cp); err != nil {
		panic(err)
	}
	return &cp
}

// Completed tasks never submit again; keep their results, not reference image bodies.
func (t *Task) releaseCompletedRequest() bool {
	if (t.Request == nil && t.RequestData == nil) || (t.Status != StatusSucceeded && t.Status != StatusFailed) {
		return false
	}
	t.Request = nil
	t.RequestData = nil
	return true
}

func (t *Task) stagingFailed() bool {
	return t.Status == StatusFailed && (t.ErrorCode == "result_staging_timeout" || t.ErrorCode == "result_staging_failed")
}

// NewDiskStore 在确认任务受理前持久化，每个任务独立保存；损坏时拒绝启动。
func NewDiskStore(root string) (*MemoryStore, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	s := NewMemoryStore(nil)
	s.root = root
	if err := s.deletions.load(filepath.Join(root, "file-deletions")); err != nil {
		return nil, err
	}
	if err := s.loadTasks(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *MemoryStore) persist(t *Task) error {
	if s.root == "" {
		return nil
	}
	if filepath.Base(t.ID) != t.ID || t.ID == "." || t.ID == "" {
		return fmt.Errorf("invalid task id")
	}
	if err := s.offload(t); err != nil {
		return err
	}
	if err := WriteState(filepath.Join(s.root, t.ID+".json"), t); err != nil {
		return err
	}
	_ = s.cleanPayloads(t)
	return nil
}

func (s *MemoryStore) ListAll() []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, cloneTask(t))
	}
	for id := range s.history.byID {
		if t, err := s.lookupLocked(id); err == nil {
			out = append(out, t)
		}
	}
	return out
}

// WriteState 写入、刷盘后原子替换；目录同步保证 Linux 重启后的目录项可恢复。
func WriteState(path string, v any) error {
	buf, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(buf); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	return SyncDirectory(filepath.Dir(path))
}

// SnapshotState 是可持久化的服务状态(任务表 + 由上层并入的配置)。
type SnapshotState struct {
	Tasks []*Task `json:"tasks"`
}

// SaveSnapshot 把任务表原子写入 path。stripCredential 为 true 时
// 落盘前剥掉凭证,对应恢复后的 interrupted 处理。
func SaveSnapshot(path string, store *MemoryStore, stripCredential bool) error {
	store.mu.RLock()
	tasks := make([]*Task, 0, len(store.tasks))
	for _, t := range store.tasks {
		cp := *t
		if stripCredential {
			cp.Credential = ""
		}
		tasks = append(tasks, &cp)
	}
	for id := range store.history.byID {
		t, err := store.lookupLocked(id)
		if err != nil {
			store.mu.RUnlock()
			return err
		}
		if stripCredential {
			t.Credential = ""
		}
		tasks = append(tasks, t)
	}
	store.mu.RUnlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	buf, err := json.Marshal(SnapshotState{Tasks: tasks})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadSnapshot 从 path 恢复任务表。缺失凭证且仍在轮询的任务标记为
// interrupted,避免静默丢失;其冻结由 sub2api 侧预留 TTL 到期自然释放。
func LoadSnapshot(path string, store *MemoryStore) (int, error) {
	if info, err := os.Stat(path); err == nil {
		release, err := reserveRequest(info.Size(), info.Size())
		if err != nil {
			return 0, err
		}
		defer release()
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	var state SnapshotState
	if err := json.Unmarshal(buf, &state); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range state.Tasks {
		if t.Status == StatusProcessing && t.Credential == "" {
			t.Status = StatusRecoveryRequired
		}
		if _, ok := store.Get(t.ID); ok {
			continue
		}
		if err := store.Create(t); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
