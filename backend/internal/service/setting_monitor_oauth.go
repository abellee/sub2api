package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
)

// MonitorOAuthRevisions keeps local decisions in sync across serving instances.
type MonitorOAuthRevisions interface {
	Current(ctx context.Context) (string, error)
	Advance(ctx context.Context) error
}

type cachedMonitorOAuth struct {
	revision string
	resource string
	expires  time.Time
}

func (s *SettingService) SetMonitorOAuthRevisions(revisions MonitorOAuthRevisions) {
	s.monitorOAuthRevisions = revisions
}

func (s *SettingService) invalidateMonitorOAuth(ctx context.Context) {
	s.monitorOAuthCache.Store(&cachedMonitorOAuth{})
	if s.monitorOAuthRevisions != nil {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := s.monitorOAuthRevisions.Advance(writeCtx); err != nil {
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
	if s.monitorOAuthRevisions != nil {
		var err error
		revision, err = s.monitorOAuthRevisions.Current(ctx)
		if err != nil {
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
