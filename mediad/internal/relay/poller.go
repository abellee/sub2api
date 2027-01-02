package relay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mediad/internal/config"
	"mediad/internal/signature"
)

// CallbackConfig 是回调注册配置(经管理接口写入)。
type CallbackConfig struct {
	URL         string `json:"callback_url"`
	Secret      string `json:"callback_secret"`
	Enabled     bool   `json:"enabled"`
	MaxAttempts int    `json:"max_attempts,omitempty"`         // 0 = 默认 10
	BackoffBase int    `json:"backoff_base_seconds,omitempty"` // 0 = 默认 2s,指数退避,上限 60s
}

// Tracker 负责异步任务的轮询与回调投递。
// 每个任务一个 goroutine;服务重启后由 ResumeAll 恢复仍在
// processing 的任务,保证"弃单也会被轮询到终态并回调"。
type Tracker struct {
	hooks              videoHooks
	notifying          map[string]bool
	noticeSlots        chan struct{}
	videoWake          map[string]chan struct{}
	store              *MemoryStore
	schemas            func(id string) (*Schema, bool)
	client             *http.Client
	creativeClient     *http.Client
	cbMu               sync.RWMutex
	cb                 CallbackConfig
	ctx                context.Context
	cancel             context.CancelFunc
	now                func() time.Time
	logger             *log.Logger
	maxPoll            time.Duration // 全局轮询上限兜底
	interval           time.Duration // 全局轮询间隔兜底
	stager             *ResultStager
	configPath         string
	activeMu           sync.Mutex
	active             map[string]bool
	slots              taskSlots
	wg                 sync.WaitGroup
	createTimeout      time.Duration
	downloadAttempts   int
	runtimeSettings    *config.SettingsStore
	settingsMu         sync.Mutex
	downloadBase       string
	gameplay           chan gameplayEvent
	gameplayDropped    atomic.Uint64
	gameplayFailed     atomic.Uint64
	gameplayStarted    atomic.Bool
	gameplayConfigured atomic.Bool
}

// ConfigureRuntime is called before serving requests or resuming tasks.
func (t *Tracker) ConfigureRuntime(concurrent, pollSeconds, maxPollSeconds, downloadSeconds, attempts int) {
	t.slots.setLimit(concurrent)
	t.interval = time.Duration(pollSeconds) * time.Second
	t.maxPoll = time.Duration(maxPollSeconds) * time.Second
	t.downloadAttempts = attempts
	if t.stager != nil {
		t.stager.Client.Timeout = time.Duration(downloadSeconds) * time.Second
	}
}

// NewTracker 创建轮询器。
func NewTracker(store *MemoryStore, schemas func(id string) (*Schema, bool), client *http.Client, logger *log.Logger) *Tracker {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if logger == nil {
		logger = log.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &Tracker{
		store:   store,
		schemas: schemas,
		client:  client,

		creativeClient: newCreativeClient(),

		ctx:         ctx,
		cancel:      cancel,
		now:         time.Now,
		logger:      logger,
		maxPoll:     30 * time.Minute,
		interval:    5 * time.Second,
		active:      map[string]bool{},
		notifying:   map[string]bool{},
		noticeSlots: make(chan struct{}, 16),
		videoWake:   map[string]chan struct{}{},
		gameplay:    make(chan gameplayEvent, 2048),
	}
	store.mu.Lock()
	store.gameplay = t.queueGameplay
	store.mu.Unlock()
	return t
}

// Stop 停止全部轮询(进程退出时调用)。
func (t *Tracker) Stop() {
	t.activeMu.Lock()
	t.cancel()
	t.activeMu.Unlock()
	t.wg.Wait()
	if t.store.upstream != nil {
		t.store.upstream.db.Close()
	}
}

func (t *Tracker) SetCreateTimeout(timeout time.Duration) { t.createTimeout = timeout }

func (t *Tracker) ConfigureDownloads(base string) { t.downloadBase = base }

// SetCallback 更新回调注册配置。
func (t *Tracker) SetCallback(cfg CallbackConfig) error {
	t.cbMu.Lock()
	defer t.cbMu.Unlock()
	if t.configPath != "" {
		if err := WriteState(t.configPath, cfg); err != nil {
			return err
		}
	}
	t.cb = cfg
	t.gameplayConfigured.Store(cfg.Enabled && cfg.URL != "")
	return nil
}

func (t *Tracker) ConfigureFiles(root string, maxBytes int64) {
	t.stager = &ResultStager{Root: root, MaxBytes: maxBytes, store: t.store, Client: &http.Client{Timeout: 120 * time.Second}}
}

func (t *Tracker) LoadCallback(path string) error {
	t.configPath = path
	buf, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(buf, &t.cb); err != nil {
		return err
	}
	t.gameplayConfigured.Store(t.cb.Enabled && t.cb.URL != "")
	return nil
}

// CallbackSnapshot 返回当前回调配置(脱敏:不含 secret)。
func (t *Tracker) CallbackSnapshot() CallbackConfig {
	t.cbMu.RLock()
	defer t.cbMu.RUnlock()
	cfg := t.cb
	cfg.Secret = ""
	return cfg
}

// Track 启动一个任务的轮询 goroutine。
func (t *Tracker) Track(task *Task) {
	t.activeMu.Lock()
	defer t.activeMu.Unlock()
	t.trackLocked(task.ID)
}

func (t *Tracker) trackLocked(id string) {
	if t.ctx.Err() != nil || t.active[id] {
		return
	}
	t.active[id] = true
	wake := make(chan struct{}, 1)
	t.videoWake[id] = wake
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		defer func() {
			t.activeMu.Lock()
			defer t.activeMu.Unlock()
			delete(t.active, id)
			delete(t.videoWake, id)
			// Cover the race between an idle recovery worker exiting and a new event.
			if len(wake) > 0 {
				if x, ok := t.store.Get(id); ok && x.Status == StatusRecoveryRequired && x.autoQuery() && x.Video != nil && x.Video.pending() {
					t.trackLocked(id)
				}
			}
		}()
		if err := t.slots.acquire(t.ctx); err != nil {
			return
		}
		defer t.slots.release()
		t.run(id)
	}()
}

// ResumeAll 恢复全部 processing 任务(启动时调用)。
func (t *Tracker) ResumeAll() int {
	n := 0
	for _, task := range t.store.pendingWork(true) {
		if task.Video != nil && len(task.Video.Inbox.Notifications) > 0 {
			t.scheduleNotification(task.ID)
		}
		if task.Status == StatusRecoveryRequired && (!task.autoQuery() || t.recoveryPollInterval() == 0 && !task.videoWindowEnabled()) {
			continue
		}
		if task.CallbackState == CallbackConfirmed || task.CallbackState == CallbackExhausted {
			continue
		}
		t.Track(task)
		n++
	}
	return n
}

func (t *Tracker) trackLoop(taskID string) {
	var lastRecoveryQuery time.Time
	for {
		if t.ctx.Err() != nil {
			return
		}
		task, ok := t.store.Get(taskID)
		if !ok || (task.Status != StatusProcessing && task.Status != StatusRecoveryRequired) {
			return
		}
		schema, ok := t.taskSchema(task)
		if !ok {
			t.recovery(task, "schema_missing: cannot resume task")
			return
		}

		var settingsChanged <-chan struct{}
		if t.runtimeSettings != nil {
			settingsChanged = t.runtimeSettings.Changed()
		}
		interval, deadline := t.pollSettings()
		if q := schema.Upstream.Query; q != nil {
			if q.PollIntervalSeconds > 0 {
				interval = time.Duration(q.PollIntervalSeconds) * time.Second
			}
			if q.MaxPollSeconds > 0 {
				deadline = time.Duration(q.MaxPollSeconds) * time.Second
			}
		}
		started := task.PollStartedAt
		if started.IsZero() {
			started = task.CreatedAt
		}
		recovering := task.Status == StatusRecoveryRequired
		queryCtx := t.ctx
		cancelQuery := func() {}
		if recovering && !task.videoWindowEnabled() {
			interval := t.recoveryPollInterval()
			if interval == 0 || !task.autoQuery() || schema.Upstream.Query == nil {
				return
			}
			since := task.CreatedAt
			if task.RecoveryAt != nil {
				since = *task.RecoveryAt
			}
			expires := since.Add(recoveryLifetime)
			now := t.now()
			if !now.Before(expires) {
				return
			}
			previous := lastRecoveryQuery
			if previous.IsZero() {
				previous = since
			}
			if wait := min(previous.Add(interval).Sub(now), expires.Sub(now)); wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-t.ctx.Done():
					timer.Stop()
					return
				case <-settingsChanged:
					timer.Stop()
				case <-timer.C:
				}
				continue
			}
			lastRecoveryQuery = now
			queryCtx, cancelQuery = context.WithDeadline(t.ctx, expires)
		} else if task.Video != nil {
			proceed, again := t.prepareVideoQuery(task, interval, started.Add(deadline), settingsChanged)
			if again {
				continue
			}
			if !proceed {
				return
			}
		}
		previousID := task.UpstreamTaskID
		previousProgress := task.Progress
		status, body, release, err := t.pollOnceContext(queryCtx, task, schema)
		cancelQuery()
		savePending := previousProgress != task.Progress && err == nil && ClassifyStatus(schema, status) == "processing"
		if task.QueryByTaskID {
			if task.ErrorCode == "lookup_conflict" {
				if err == nil {
					task.Response = body
					if id := lookupProviderID(schema, body); id != task.ID {
						task.UpstreamTaskID = id
					}
				}
				t.reviewLookup(task, "conflicting request; verify the original upstream task")
				release()
				return
			}
			if task.Video != nil {
				if task.Video.RetryAt != nil && err == errLookupMissing && !recovering && t.now().Before(started.Add(deadline)) {
					release()
					t.retryUnstarted(task, schema)
					continue
				}
				if err == nil || err == errSubmissionUnknown || err == errSubmitting {
					task.Video.RetryAt = nil
				}
				if err == nil {
					task.Video.Unknown = false
				}
				if err == errSubmissionUnknown || err == errSubmitting {
					task.Video.Unknown = true
				}
				if err == errSubmissionFailed || err == nil && ClassifyStatus(schema, status) != "processing" {
					t.videoResultSource(task)
				}
			}
			if t.handleLookupState(task, schema, body, err) {
				release()
				return
			}
			if err == nil && task.UpstreamTaskID == "" {
				if id := lookupProviderID(schema, body); id != "" && id != task.ID {
					task.acceptProviderID(id)
				}
			}
			// A pending submission can supply the backup ID. Only a confirmed
			// rendering status clears an earlier creation error.
			changed := previousID != task.UpstreamTaskID
			if err == nil && (changed || task.ResponseStatus >= 400 || task.PrivateCause != "") {
				task.PrivateCause = ""
				task.ResponseStatus = http.StatusOK
				changed = true
				if recovering && task.Video == nil && previousID == "" && task.UpstreamTaskID != "" && ClassifyStatus(schema, status) == "processing" {
					task.Status = StatusProcessing
					task.PollStartedAt = t.now()
					task.RecoveryAt = nil
					task.ErrorMessage = ""
					recovering = false
					started = task.PollStartedAt
				}
			}
			savePending = savePending || changed || task.Video != nil && (err != nil || ClassifyStatus(schema, status) == "processing")
		}
		if savePending && !t.saveResult(task) {
			release()
			return
		}
		if err == nil {
			switch ClassifyStatus(schema, status) {
			case "succeeded":
				usage, unit, uerr := extractTaskUsage(schema, task, body)
				var usageOut *Usage
				if uerr == nil {
					usageOut = &Usage{Quantity: usage, Unit: unit}
				}
				task.Response = body
				task.Result = ExtractResult(schema, body)
				saved := t.saveResult(task)
				body = nil
				release()
				if saved {
					if unit == UnitSecond {
						usageOut = t.happyWanUsage(task, usageOut)
					}
					t.complete(task, StatusSucceeded, usageOut, nil, "")
				}
				return
			case "failed":
				message := ExtractErrorMessage(schema, body)
				if task.CreativeOperation != "" {
					task.PrivateCause = ""
					if message == "" {
						task.PrivateCause = creativeFailureText("", body)
					}
				}
				t.complete(task, StatusFailed, nil, ExtractResult(schema, body), firstNonEmpty(message, "upstream task failed"))
				release()
				return
			default:
				// 仍在进行,继续轮询。
			}
		}
		body = nil
		release()
		if recovering && task.videoWindowEnabled() && !task.Video.LastQuery.Before(task.CreatedAt.Add(t.store.videoWindow())) {
			task.Video.FinalChecked = true
			t.saveResult(task)
			return
		}
		if recovering {
			continue
		}
		// 停机可能超过原等待上限，恢复时先查一次，不能丢掉已完成的结果。
		if t.now().Sub(started) >= deadline {
			if err != nil {
				task.PrivateCause = "poll timeout; last upstream query: " + upstreamCause(err)
			}
			t.recovery(task, "poll_timeout: result is unknown; resume query after checking upstream")
			continue
		}
		// 查询失败视为瞬时问题,持续重试直到 deadline,避免把上游抖动误判成失败。

		if task.Video != nil {
			continue
		}
		sleep := interval + time.Duration(rand.Int63n(int64(time.Second))) // 抖动,避免整点齐步
		select {
		case <-t.ctx.Done():
			return
		case <-settingsChanged:
		case <-time.After(sleep):
		}
	}
}

func (t *Tracker) recoveryPollInterval() time.Duration {
	if t.runtimeSettings == nil {
		return 0
	}
	return time.Duration(t.runtimeSettings.Active().RecoveryPollIntervalSeconds) * time.Second
}

// pollOnce 查询一次上游任务状态,返回(状态串, 响应体, 错误)。
func (t *Tracker) pollOnce(task *Task, schema *Schema) (string, []byte, func(), error) {
	return t.pollOnceContext(t.ctx, task, schema)
}

func (t *Tracker) pollOnceContext(parent context.Context, task *Task, schema *Schema) (string, []byte, func(), error) {
	id := task.queryID()
	status, body, release, err := t.pollByID(parent, task, schema, id)
	if task.Video != nil {
		return status, body, release, err
	}
	if (err != errLookupMissing && err != errSubmissionUnknown) || task.UpstreamTaskID == "" ||
		task.UpstreamTaskID == id || task.ErrorCode == "lookup_conflict" {
		return status, body, release, err
	}
	// Never hold both response reservations while waiting for the second one.
	release()
	return t.pollByID(parent, task, schema, task.UpstreamTaskID)
}

func (t *Tracker) pollByID(parent context.Context, task *Task, schema *Schema, id string) (status string, body []byte, release func(), err error) {
	task.ErrorArchive = "-"
	var code int
	if task.QueryByTaskID {
		defer func() {
			if err != nil || task.Video == nil && id != task.ID {
				t.recordLookup(task, id, code, err)
			}
		}()
	}
	q := schema.Upstream.Query
	if q == nil {
		return "", nil, func() {}, fmt.Errorf("schema %q has no query spec", task.SchemaID)
	}
	endpoint := BuildQueryURL(task.UpstreamURL, q.Path, id)

	req, err := http.NewRequestWithContext(parent, strings.ToUpper(firstNonEmpty(q.Method, http.MethodGet)), endpoint, nil)
	if err != nil {
		return "", nil, func() {}, err
	}
	for name, tmpl := range schema.Request.Credential {
		req.Header.Set(name, renderTaskTemplate(tmpl, task))
	}
	for name, tmpl := range schema.Request.HeaderParams {
		req.Header.Set(name, renderTaskTemplate(tmpl, task))
	}
	timeout := 30 * time.Second
	if q.TimeoutSeconds > 0 {
		timeout = time.Duration(q.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req = req.WithContext(ctx)

	resp, err := t.client.Do(req)
	if err != nil {
		return "", nil, func() {}, err
	}
	defer resp.Body.Close()
	code = resp.StatusCode
	body, release, err = t.bufferedResponse(parent, task, "query", resp, 16<<20)
	if err != nil {
		return "", nil, release, err
	}
	if task.QueryByTaskID {
		if state := lookupState(task, schema, body, code, "query"); state != nil {
			if state == errSubmissionFailed {
				_, _ = extractQuery(schema, body, task)
			}
			return "", body, release, state
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", body, release, fmt.Errorf("upstream query status %d", resp.StatusCode)
	}
	status, err = extractQuery(schema, body, task)
	if err != nil {
		return "", body, release, err
	}
	return status, body, release, nil
}

// complete 落终态并投递回调。usage 传 nil 表示失败/不计费。
func (t *Tracker) complete(task *Task, status string, usage *Usage, result map[string]any, errMsg string) {
	if t.ctx.Err() != nil {
		return
	}
	now := t.now()
	task.Status = status
	task.Usage = usage
	if result != nil {
		task.Result = result
	}
	task.ErrorMessage = errMsg
	task.CompletedAt = &now
	task.CallbackState = CallbackPending
	if status == StatusFailed && len(task.Files) == 0 {
		task.FilesAcknowledged = true
	}
	if status == StatusSucceeded && t.stager != nil {
		task.Status = StatusDownloading
		if !t.saveResult(task) {
			return
		}
		t.finishFiles(task)
		return
	}
	if !t.saveResult(task) {
		return
	}
	t.deliver(task)
}

// deliver 按 CallbackConfig 投递回调,指数退避重试直到确认或耗尽。
// 任何 2xx 均视为 sub2api 已确认(含 already_settled)。
func (t *Tracker) deliver(task *Task) {
	// Older completed jobs can be repaired without submitting generation again.
	if task.Status == StatusSucceeded && task.Usage == nil && !(task.ManualSettlement != nil && task.Schema != nil && usageUnit(task.Schema) == UnitSecond) {
		if schema, ok := t.taskSchema(task); ok {
			quantity, unit, err := extractTaskUsage(schema, task, t.store.responseMetadata(task))
			if schema.Response.Usage.Quantity == "$result_files" && len(task.Files) > 0 {
				quantity = float64(len(task.Files))
				unit = usageUnit(schema)
				err = nil
			}
			if err == nil && quantity > 0 {
				task.Usage = &Usage{Quantity: quantity, Unit: unit}
				if !t.saveResult(task) {
					return
				}
			}
		}
	}
	video := task.hasRemoteVideo()
	missingUsage := task.Usage == nil || task.Usage.Quantity <= 0
	if video && (missingUsage || task.ManualSettlement != nil || task.RecoveryAt != nil || task.CallbackAttempts > 0 || task.CallbackState == CallbackDisabled || len(task.VideoArchives) > 0 || !t.CallbackSnapshot().Enabled) {
		if !t.archiveVideos(task) {
			return
		}
		if missingUsage {
			task.CallbackState = CallbackExhausted
			t.saveResult(task)
			return
		}
	}
	if task.Status == StatusSucceeded && len(task.Files) > 0 {
		if err := t.prepareDownloadLinks(task); err != nil {
			t.logger.Printf("prepare result download links: %v", err)
			return
		}
	}
	t.cbMu.RLock()
	cfg := t.cb
	t.cbMu.RUnlock()

	if !cfg.Enabled || cfg.URL == "" {
		task.CallbackState = CallbackDisabled
		task.LastCallbackError = "callback not configured or disabled"
		_ = t.store.Update(task)
		return
	}
	maxAttempts := cfg.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 10
	}
	// Retrying the identical event cannot supply missing billable seconds.
	if task.Status == StatusSucceeded && (task.Usage == nil || task.Usage.Quantity <= 0) && task.Schema != nil && usageUnit(task.Schema) == UnitSecond {
		maxAttempts = 1
	}
	base := time.Duration(cfg.BackoffBase) * time.Second
	if base <= 0 {
		base = 2 * time.Second
	}

	payload, err := BuildCallbackPayload(task)
	if err != nil {
		t.logger.Printf("[mediad] build callback payload for %s: %v", task.ID, err)
		return
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		t.logger.Printf("[mediad] bad callback url: %v", err)
		return
	}
	if u.Path == "" {
		u.Path = "/"
	}

	var lastErr string
	for attempt := task.CallbackAttempts + 1; attempt <= maxAttempts; attempt++ {
		if t.ctx.Err() != nil {
			return
		}
		ts := fmt.Sprintf("%d", t.now().Unix())
		sig := signature.Sign(cfg.Secret, ts, http.MethodPost, u.Path, payload)

		ctx, cancel := context.WithTimeout(t.ctx, 10*time.Minute)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payload))
		if err != nil {
			cancel()
			lastErr = err.Error()
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Media-Timestamp", ts)
		req.Header.Set("X-Media-Signature", sig)
		req.Header.Set("X-Media-Event", "task.completed")

		resp, err := t.client.Do(req)
		if err == nil {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				now := t.now()
				task.CallbackState = CallbackConfirmed
				task.CallbackAttempts = attempt
				task.LastCallbackAt = &now
				task.LastCallbackError = ""
				if err := t.store.Update(task); err != nil {
					t.logger.Printf("[mediad] persist notification confirmation %s: %v", task.ID, err)
				} else if task.Video != nil {
					t.scheduleNotification(task.ID)
				}
				cancel()
				return
			}
			lastErr = fmt.Sprintf("callback status %d", resp.StatusCode)
			var failure struct {
				Reason string `json:"reason"`
			}
			if json.Unmarshal(data, &failure) == nil {
				switch failure.Reason {
				case "billing", "release", "register", "publish", "owner", "originalGroup", "connection":
					lastErr = "settlement:" + failure.Reason
					if resp.StatusCode == http.StatusUnprocessableEntity {
						maxAttempts = attempt
					}
				}
			}
		} else {
			lastErr = err.Error()
		}

		cancel()
		task.CallbackAttempts = attempt
		task.LastCallbackError = lastErr
		_ = t.store.Update(task)
		// The first negative acknowledgement is the earliest indication of a
		// billing failure. Preserve the video before waiting for the next retry.
		if video && len(task.VideoArchives) == 0 {
			if !t.archiveVideos(task) || t.prepareDownloadLinks(task) != nil {
				return
			}
			payload, err = BuildCallbackPayload(task)
			if err != nil {
				return
			}
		}

		if attempt == maxAttempts {
			break
		}
		backoff := base
		for i := 1; i < attempt && backoff < 60*time.Second; i++ {
			backoff *= 2
		}
		if backoff > 60*time.Second {
			backoff = 60 * time.Second
		}
		select {
		case <-t.ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
	now := t.now()
	task.CallbackState = CallbackExhausted
	task.LastCallbackAt = &now
	_ = t.store.Update(task)
	t.logger.Printf("[mediad] callback exhausted for task %s after %d attempts: %s", task.ID, maxAttempts, lastErr)
}

// DeliverRaw 向当前注册的回调地址投递一条签名 payload(测试回调用)。
// 返回上游 HTTP 状态码与错误;任何错误都不重试(测试语义)。
func (t *Tracker) DeliverRaw(event string, payload []byte) (int, error) {
	status, _, err := t.deliverRaw(t.ctx, event, payload)
	return status, err
}

func (t *Tracker) deliverRaw(ctx context.Context, event string, payload []byte) (int, []byte, error) {
	t.cbMu.RLock()
	cfg := t.cb
	t.cbMu.RUnlock()
	if !cfg.Enabled || cfg.URL == "" {
		return 0, nil, fmt.Errorf("callback not configured or disabled")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return 0, nil, fmt.Errorf("bad callback url: %w", err)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	ts := fmt.Sprintf("%d", t.now().Unix())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Media-Timestamp", ts)
	req.Header.Set("X-Media-Signature", signature.Sign(cfg.Secret, ts, http.MethodPost, u.Path, payload))
	req.Header.Set("X-Media-Event", event)

	resp, err := t.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	limit := int64(64 << 10)
	if event == "video.archive" {
		limit = 2 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, raw, fmt.Errorf("callback status %d", resp.StatusCode)
	}
	return resp.StatusCode, raw, nil
}

// CallbackEventTaskCompleted 是回调事件名。
const CallbackEventTaskCompleted = "task.completed"

// BuildCallbackPayload 组装终态回调 body(sub2api 侧据此结算)。
func BuildCallbackPayload(task *Task) ([]byte, error) {
	result := task.Result
	if len(task.Files) > 0 {
		// Files or private URL mappings are saved; callbacks carry only public metadata.
		result = map[string]any{}
		for _, k := range []string{"duration", "resolution", "size"} {
			if v, ok := task.Result[k]; ok {
				result[k] = v
			}
		}
	}
	payload := map[string]any{
		"manual":            task.ManualSettlement != nil,
		"event":             CallbackEventTaskCompleted,
		"inbound_endpoint":  task.InboundEndpoint,
		"upstream_endpoint": task.UpstreamEndpoint,
		"task_id":           task.ID,
		"reservation_id":    task.ReservationID,
		"upstream_task_id":  task.UpstreamTaskID,
		"schema_id":         task.SchemaID,
		"model":             task.Model,
		"user_id":           task.UserID,
		"key_id":            task.KeyID,
		"group_id":          task.GroupID,
		"status":            task.Status,
		"files":             task.Files,
		"parameters":        task.Parameters,
		"result":            result,
		"error_message":     task.ErrorMessage,
		"created_at":        task.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	if task.AccountID > 0 {
		payload["account_id"] = task.AccountID
	} else if task.Status == StatusSucceeded && task.Credential != "" {
		// Older tasks have no ID. Match their original account without sending the key.
		payload["legacy_account_fingerprint"] = fmt.Sprintf("%x", sha256.Sum256([]byte(task.ID+"\x00"+task.UpstreamURL+"\x00"+task.Credential)))
	}
	if task.MonitorAttempt != "" {
		payload["monitor_attempt"] = task.MonitorAttempt
	}
	if task.Status == StatusFailed && task.ResponseStatus >= 400 && (task.CreativeOperation != "" || task.MonitorAttempt != "") {
		payload["response_status"] = task.ResponseStatus
	}
	if task.CreativeOperation != "" {
		payload["creative_operation"] = task.CreativeOperation
		payload["creative_lookup"] = task.IdempotencyKey
	}
	if task.Status == StatusFailed && task.CreativeOperation != "" {
		message := firstNonEmpty(task.PrivateCause, task.ErrorMessage)
		payload["error_message"] = message[:min(len(message), 4096)]
	}
	if task.Status == StatusSucceeded && len(task.VideoArchives) > 0 {
		sources := map[string]string{}
		for _, f := range task.Files {
			if a := task.VideoArchives[f.ID]; a.URL != "" {
				sources[f.ID] = a.Source
			}
		}
		payload["video_sources"] = sources
	}
	if task.CompletedAt != nil {
		payload["completed_at"] = task.CompletedAt.UTC().Format(time.RFC3339Nano)
	}
	if task.Usage != nil {
		payload["usage"] = task.Usage
	} else {
		payload["usage"] = nil
	}
	return json.Marshal(payload)
}

// renderTaskTemplate 以任务上下文渲染凭证/头模板。
func renderTaskTemplate(tmpl string, task *Task) string {
	return renderTemplate(tmpl, AssembleInput{
		Credential: task.Credential,
		UserID:     task.UserID,
		KeyID:      task.KeyID,
		GroupID:    task.GroupID,
		Model:      task.Model,
	})
}

// usageUnit 返回 schema 的计费单位(缺省 image)。
func usageUnit(schema *Schema) string {
	if schema.Response.Usage.Unit == "" {
		return UnitImage
	}
	return schema.Response.Usage.Unit
}
