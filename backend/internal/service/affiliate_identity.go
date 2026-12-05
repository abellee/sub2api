package service

import (
	"context"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

var (
	ErrAffiliateSameUser            = infraerrors.BadRequest("AFFILIATE_SAME_USER", "accounts identified as the same user cannot have an invitation relationship")
	ErrAffiliateCycle               = infraerrors.BadRequest("AFFILIATE_CYCLE", "invitation relationship would create a cycle")
	ErrAffiliateRelationshipChanged = infraerrors.Conflict("AFFILIATE_RELATIONSHIP_CHANGED", "invitation relationship changed, refresh and try again")
)

// Hashes are keyed on the server; IP alone never identifies the same user.
type AffiliateIdentity struct {
	DeviceHash      string
	FingerprintHash string
	IPHash          string
}

type affiliateIdentityContextKey struct{}

func WithAffiliateIdentity(ctx context.Context, identity *AffiliateIdentity) context.Context {
	return context.WithValue(ctx, affiliateIdentityContextKey{}, identity)
}

func AffiliateIdentityFromContext(ctx context.Context) *AffiliateIdentity {
	if ctx == nil {
		return nil
	}
	identity, _ := ctx.Value(affiliateIdentityContextKey{}).(*AffiliateIdentity)
	return identity
}

func (s *AffiliateService) RecordIdentity(ctx context.Context, userID int64) error {
	identity := AffiliateIdentityFromContext(ctx)
	if s == nil || s.repo == nil || userID <= 0 || identity == nil || identity.DeviceHash == "" {
		return nil
	}
	return s.repo.RecordAffiliateIdentity(ctx, userID, *identity)
}

// An identity storage failure must not block login, but binding still fails closed.
func (s *AuthService) RecordAffiliateIdentity(ctx context.Context, userID int64) {
	if s == nil || s.affiliateService == nil {
		return
	}
	if err := s.affiliateService.RecordIdentity(ctx, userID); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to record affiliate identity for user %d: %v", userID, err)
	}
}

func (s *AffiliateService) AdminBindInviter(ctx context.Context, userID, inviterID int64) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if userID <= 0 || inviterID <= 0 {
		return ErrUserNotFound
	}
	if userID == inviterID {
		return ErrAffiliateSameUser
	}
	first, err := s.repo.BindInviter(ctx, userID, inviterID)
	if err != nil {
		return err
	}
	if first {
		publishGameplay(ctx, "affiliate.bound", inviterID, gameplayValue(userID), "inviter_id", inviterID, "invitee_id", userID)
	}
	return nil
}

func (s *AffiliateService) AdminUnbindInviter(ctx context.Context, userID, inviterID int64) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if userID <= 0 || inviterID <= 0 {
		return ErrUserNotFound
	}
	return s.repo.UnbindInviter(ctx, userID, inviterID)
}
