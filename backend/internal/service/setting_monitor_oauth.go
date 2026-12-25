package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const monitorOAuthRevisionKey = "settings:monitor_oauth:revision"

type cachedMonitorOAuth struct {
	revision string
	resource string
	expires  time.Time
}

// SetMonitorOAuthRedis shares cache invalidations across servers during rolling deployments.
func (s *SettingService) SetMonitorOAuthRedis(client *redis.Client) {
	s.monitorOAuthRedis = client
}

func (s *SettingService) invalidateMonitorOAuth(ctx context.Context) {
	s.monitorOAuthCache.Store(&cachedMonitorOAuth{})
	if s.monitorOAuthRedis != nil {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := s.monitorOAuthRedis.Set(writeCtx, monitorOAuthRevisionKey, time.Now().UnixNano(), 2*time.Minute).Err(); err != nil {
			slog.Warn("could not invalidate monitor authorization cache on peer servers", "error", err)
		}
	}
}

// MonitorOAuthResource returns the trusted desktop audience, or an empty string
// when disabled. A site without MCP can use its configured frontend origin.
func (s *SettingService) MonitorOAuthResource(ctx context.Context) string {
	if s == nil || s.cfg == nil {
		return ""
	}
	current := s.monitorOAuthCache.Load()
	var revision string
	if s.monitorOAuthRedis != nil {
		var err error
		revision, err = s.monitorOAuthRedis.Get(ctx, monitorOAuthRevisionKey).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			return ""
		}
	}
	if current != nil && current.revision == revision && time.Now().Before(current.expires) {
		return current.resource
	}
	enabled, err := s.settingRepo.GetValue(ctx, SettingKeyMonitorOAuthEnabled)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return ""
	}
	next := &cachedMonitorOAuth{revision: revision, expires: time.Now().Add(time.Minute)}
	if enabled == "true" {
		base := s.cfg.MCP
		if !base.Enabled() {
			base.PublicURL = strings.TrimRight(s.GetFrontendURL(ctx), "/") + "/api/v1/mcp"
		}
		if base.Validate() == nil {
			next.resource = strings.TrimSuffix(base.PublicURL, "/api/v1/mcp") + MonitorResourcePath
		}
	}
	// A concurrent settings save takes precedence over an older cold read.
	if !s.monitorOAuthCache.CompareAndSwap(current, next) {
		latest := s.monitorOAuthCache.Load()
		if latest.revision != revision {
			return ""
		}
		return latest.resource
	}
	return next.resource
}
