package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const (
	threeNetworkConfigKey = "three_network_optimization_config"
	threeNetworkStateKey  = "three_network_optimization_state"
	threeNetworkLockKey   = "three-network-optimization"
	ThreeNetworkDomain    = "cn.dontblockme.men"
	threeNetworkRelayIP   = "144.34.146.235"
	threeNetworkVEID      = "2252241"
)

type ThreeNetworkSettings struct {
	IntervalMinutes    int                       `json:"interval_minutes"`
	DirectThresholdGiB float64                   `json:"direct_threshold_gib"`
	APIKeyConfigured   bool                      `json:"api_key_configured"`
	Notifications      ThreeNetworkNotifications `json:"notifications"`
}

type ThreeNetworkSettingsUpdate struct {
	APIKey             string                     `json:"api_key"`
	IntervalMinutes    int                        `json:"interval_minutes"`
	DirectThresholdGiB float64                    `json:"direct_threshold_gib"`
	Notifications      *ThreeNetworkNotifications `json:"notifications,omitempty"`
}

type threeNetworkConfig struct {
	ThreeNetworkSettings
	EncryptedAPIKey string `json:"encrypted_api_key"`
}

type ThreeNetworkQuota struct {
	TotalBytes     float64   `json:"total_bytes"`
	UsedBytes      float64   `json:"used_bytes"`
	RemainingBytes float64   `json:"remaining_bytes"`
	NextResetAt    time.Time `json:"next_reset_at"`
}

type ThreeNetworkState struct {
	Quota                *ThreeNetworkQuota         `json:"quota"`
	Mode                 string                     `json:"mode"`
	LastCheckedAt        *time.Time                 `json:"last_checked_at"`
	NextCheckAt          *time.Time                 `json:"next_check_at"`
	LastSwitchedAt       *time.Time                 `json:"last_switched_at"`
	WaitingForReset      bool                       `json:"waiting_for_reset"`
	LastError            string                     `json:"last_error"`
	DirectUntilReset     int64                      `json:"direct_until_reset,omitempty"`
	QuotaWarningCycle    int64                      `json:"quota_warning_cycle,omitempty"`
	SwitchTarget         string                     `json:"switch_target,omitempty"`
	SwitchStartedAt      *time.Time                 `json:"switch_started_at,omitempty"`
	PendingNotifications []threeNetworkNotification `json:"pending_notifications,omitempty"`
	NotificationError    string                     `json:"notification_error"`
}

type ThreeNetworkStatus struct {
	ThreeNetworkSettings
	ThreeNetworkState
	Domain                  string `json:"domain"`
	DNSConfigured           bool   `json:"dns_configured"`
	NotificationsConfigured bool   `json:"notifications_configured"`
}

// The user endpoint exposes only the cached route and traffic display data.
type ThreeNetworkEndpointStatus struct {
	Mode       string             `json:"mode"`
	Quota      *ThreeNetworkQuota `json:"quota"`
	ResumesAt  *time.Time         `json:"resumes_at"`
	ServerTime time.Time          `json:"server_time"`
}

func (s *ThreeNetworkOptimizationService) EndpointStatus(ctx context.Context) (*ThreeNetworkEndpointStatus, error) {
	values, err := s.repo.GetMultiple(ctx, []string{threeNetworkStateKey})
	if err != nil {
		return nil, err
	}
	state := ThreeNetworkState{Mode: "unknown"}
	if raw := values[threeNetworkStateKey]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			return nil, err
		}
	}
	status := &ThreeNetworkEndpointStatus{Mode: state.Mode, Quota: state.Quota, ServerTime: s.now().UTC()}
	if state.DirectUntilReset > 0 {
		at := time.Unix(state.DirectUntilReset, 0).UTC()
		status.ResumesAt = &at
	} else if state.Mode == "direct" && state.Quota != nil {
		status.ResumesAt = &state.Quota.NextResetAt
	}
	return status, nil
}

type ThreeNetworkOptimizationService struct {
	repo       SettingRepository
	encryptor  SecretEncryptor
	db         *sql.DB
	leader     LeaderLockCache
	dnsConfig  config.ThreeNetworkOptimizationConfig
	httpClient *http.Client
	kiwiURL    string
	cfURL      string
	now        func() time.Time
	mu         sync.Mutex
	once       sync.Once
	cancel     context.CancelFunc
	done       chan struct{}
	wake       chan struct{}
}

func NewThreeNetworkOptimizationService(repo SettingRepository, encryptor SecretEncryptor, cfg *config.Config, leader LeaderLockCache, db *sql.DB) *ThreeNetworkOptimizationService {
	return &ThreeNetworkOptimizationService{
		repo: repo, encryptor: encryptor, dnsConfig: cfg.ThreeNetworkOptimization, leader: leader, db: db,
		httpClient: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("API redirects are not allowed")
		}},
		kiwiURL: "https://api.64clouds.com/v1/getServiceInfo", cfURL: "https://api.cloudflare.com/client/v4",
		now: time.Now, done: make(chan struct{}), wake: make(chan struct{}, 1),
	}
}

func (s *ThreeNetworkOptimizationService) Start() {
	s.once.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		go func() {
			defer close(s.done)
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				if err := s.runDue(ctx); err != nil && ctx.Err() == nil {
					slog.Error("three-network optimization check failed", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				case <-s.wake:
				}
			}
		}()
	})
}

func (s *ThreeNetworkOptimizationService) Stop() {
	if s != nil && s.cancel != nil {
		s.cancel()
		<-s.done
	}
}

func (s *ThreeNetworkOptimizationService) load(ctx context.Context) (threeNetworkConfig, ThreeNetworkState, error) {
	cfg := threeNetworkConfig{ThreeNetworkSettings: ThreeNetworkSettings{IntervalMinutes: 5, DirectThresholdGiB: 100}}
	state := ThreeNetworkState{Mode: "unknown"}
	values, err := s.repo.GetMultiple(ctx, []string{threeNetworkConfigKey, threeNetworkStateKey})
	if err != nil {
		return cfg, state, err
	}
	for key, target := range map[string]any{threeNetworkConfigKey: &cfg, threeNetworkStateKey: &state} {
		if raw := values[key]; raw != "" {
			if err := json.Unmarshal([]byte(raw), target); err != nil {
				return cfg, state, fmt.Errorf("decode %s: %w", key, err)
			}
		}
	}
	cfg.APIKeyConfigured = cfg.EncryptedAPIKey != ""
	if cfg.Notifications.WarningThresholdGiB == 0 {
		cfg.Notifications.WarningThresholdGiB = cfg.DirectThresholdGiB * 2
	}
	return cfg, state, nil
}

func (s *ThreeNetworkOptimizationService) Status(ctx context.Context) (*ThreeNetworkStatus, error) {
	cfg, state, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return &ThreeNetworkStatus{
		ThreeNetworkSettings: cfg.ThreeNetworkSettings, ThreeNetworkState: state, Domain: ThreeNetworkDomain,
		DNSConfigured:           (s.dnsConfig.CloudflareAPIToken != "" || s.dnsConfig.CloudflareAPITokenFile != "") && net.ParseIP(s.dnsConfig.DirectIP).To4() != nil,
		NotificationsConfigured: s.dnsConfig.PushURL != "" && (s.dnsConfig.PushToken != "" || s.dnsConfig.PushTokenFile != ""),
	}, nil
}

func (s *ThreeNetworkOptimizationService) SaveSettings(ctx context.Context, in ThreeNetworkSettingsUpdate) (*ThreeNetworkStatus, error) {
	if in.IntervalMinutes < 1 || in.IntervalMinutes > 1440 {
		return nil, infraerrors.BadRequest("INVALID_CHECK_INTERVAL", "查询间隔须为 1–1440 分钟")
	}
	if math.IsNaN(in.DirectThresholdGiB) || math.IsInf(in.DirectThresholdGiB, 0) || in.DirectThresholdGiB <= 0 || in.DirectThresholdGiB > 1000000 {
		return nil, infraerrors.BadRequest("INVALID_DIRECT_THRESHOLD", "直连切换阈值须大于 0，且不超过 1000000 GiB")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	release, acquired := tryAcquireSingletonLeaderLock(ctx, s.leader, s.db, threeNetworkLockKey, uuid.NewString(), 2*time.Minute)
	if !acquired {
		return nil, infraerrors.New(http.StatusConflict, "THREE_NETWORK_BUSY", "正在查询流量，请稍后保存")
	}
	defer release()
	cfg, state, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	if in.Notifications != nil {
		cfg.Notifications = *in.Notifications
	}
	if err := cfg.Notifications.validate(in.DirectThresholdGiB); err != nil {
		return nil, err
	}
	if in.APIKey != "" {
		cfg.EncryptedAPIKey, err = s.encryptor.Encrypt(in.APIKey)
		if err != nil {
			return nil, errors.New("保存 API Key 失败")
		}
	}
	if cfg.EncryptedAPIKey == "" {
		return nil, infraerrors.BadRequest("API_KEY_REQUIRED", "请输入搬瓦工 API Key")
	}
	cfg.IntervalMinutes, cfg.DirectThresholdGiB = in.IntervalMinutes, in.DirectThresholdGiB
	// Editing settings must not shorten the half-hour wait for a delayed reset.
	if !state.WaitingForReset {
		state.NextCheckAt = nil
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	stateJSON, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetMultiple(ctx, map[string]string{threeNetworkConfigKey: string(cfgJSON), threeNetworkStateKey: string(stateJSON)}); err != nil {
		return nil, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return s.Status(ctx)
}

func (s *ThreeNetworkOptimizationService) saveState(ctx context.Context, state ThreeNetworkState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.repo.Set(ctx, threeNetworkStateKey, string(data))
}

func (s *ThreeNetworkOptimizationService) runDue(parent context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	release, acquired := tryAcquireSingletonLeaderLock(ctx, s.leader, s.db, threeNetworkLockKey, uuid.NewString(), 2*time.Minute)
	if !acquired {
		return nil
	}
	defer release()
	cfg, state, err := s.load(ctx)
	if err != nil || !cfg.APIKeyConfigured {
		return err
	}
	now := s.now().UTC()
	if state.NextCheckAt != nil && now.Before(*state.NextCheckAt) {
		return s.deliverNotifications(ctx, &state, cfg.Notifications, now)
	}
	key, err := s.encryptor.Decrypt(cfg.EncryptedAPIKey)
	if err != nil {
		err = errors.New("读取 API Key 失败，请重新保存")
	} else {
		var quota *ThreeNetworkQuota
		quota, err = s.fetchQuota(ctx, key)
		if err == nil {
			state.Quota, state.LastCheckedAt = quota, &now
			if state.DirectUntilReset > 0 && now.Unix() >= state.DirectUntilReset && quota.NextResetAt.Unix() > state.DirectUntilReset && quota.NextResetAt.After(now) {
				state.DirectUntilReset = 0
			}
			if quota.RemainingBytes < cfg.DirectThresholdGiB*(1<<30) && state.DirectUntilReset == 0 {
				state.DirectUntilReset = quota.NextResetAt.Unix()
			}
		}
	}
	state.WaitingForReset = state.DirectUntilReset > 0 && now.Unix() >= state.DirectUntilReset
	next := now.Add(time.Duration(cfg.IntervalMinutes) * time.Minute)
	if state.WaitingForReset {
		next = now.Add(30 * time.Minute)
	} else {
		var reset time.Time
		if state.DirectUntilReset > 0 {
			reset = time.Unix(state.DirectUntilReset, 0).UTC()
		} else if state.Quota != nil {
			reset = state.Quota.NextResetAt
		}
		if reset.After(now) && reset.Before(next) {
			next = reset
		}
	}
	state.NextCheckAt = &next
	state.LastError = ""
	if err != nil {
		state.LastError = err.Error()
		if err := s.saveState(ctx, state); err != nil {
			return err
		}
		return s.deliverNotifications(ctx, &state, cfg.Notifications, now)
	}
	// Persist the reset latch before changing DNS, so a restart cannot clear it.
	if err := s.saveState(ctx, state); err != nil {
		return err
	}
	target := "optimized"
	if state.DirectUntilReset > 0 {
		target = "direct"
	}
	mode, changed, err := s.reconcileDNS(ctx, target, func() error {
		if state.SwitchTarget == target {
			return nil
		}
		state.SwitchTarget, state.SwitchStartedAt = target, &now
		state.queueNotification(cfg.Notifications, target, "starting", now)
		if err := s.saveState(ctx, state); err != nil {
			return err
		}
		return s.deliverNotifications(ctx, &state, cfg.Notifications, now)
	})
	state.Mode = mode
	if err != nil {
		state.LastError = err.Error()
	} else {
		if changed || state.SwitchTarget == target {
			state.LastSwitchedAt = &now
			state.queueNotification(cfg.Notifications, target, "completed", now)
		}
		state.SwitchTarget, state.SwitchStartedAt = "", nil
		state.planQuotaWarning(cfg.Notifications, now)
	}
	if err := s.saveState(ctx, state); err != nil {
		return err
	}
	return s.deliverNotifications(ctx, &state, cfg.Notifications, now)
}
