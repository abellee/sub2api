package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

func (a *Account) MediaRelayBaseURL() string {
	if a.Platform == PlatformGrok {
		return strings.TrimSuffix(strings.TrimRight(a.GetGrokMediaBaseURL(), "/"), "/v1")
	}
	return a.GetBaseURL()
}

// MediaSettlementAccount loads the account that submitted the task, even if it
// has since stopped accepting new work. Never schedule another account here.
func (s *OpenAIGatewayService) MediaSettlementAccount(ctx context.Context, accountID, groupID int64, taskID, legacyFingerprint string) (*Account, error) {
	if accountID > 0 {
		account, err := s.accountRepo.GetByID(ctx, accountID)
		if err == nil && account == nil {
			return nil, ErrAccountNotFound
		}
		return account, err
	}
	// Pre-upgrade tasks only have the original URL and credential. Accept a unique match.
	if groupID <= 0 || taskID == "" || legacyFingerprint == "" {
		return nil, ErrAccountNotFound
	}
	accounts, err := s.accountRepo.ListAllWithFilters(ctx, "", "", "", "", groupID, "", "")
	if err != nil {
		return nil, err
	}
	var original *Account
	for i := range accounts {
		a := &accounts[i]
		digest := sha256.Sum256([]byte(taskID + "\x00" + a.MediaRelayBaseURL() + "\x00" + a.GetCredential("api_key")))
		if fmt.Sprintf("%x", digest) != legacyFingerprint {
			continue
		}
		if original != nil {
			return nil, errors.New("multiple accounts match the original media task")
		}
		original = a
	}
	if original == nil {
		return nil, ErrAccountNotFound
	}
	return original, nil
}
