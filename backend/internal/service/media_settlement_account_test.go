package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type mediaSettlementRepo struct {
	AccountRepository
	stored []Account
}

func (r *mediaSettlementRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	for i := range r.stored {
		if r.stored[i].ID == id {
			return &r.stored[i], nil
		}
	}
	return nil, ErrAccountNotFound
}
func (r *mediaSettlementRepo) ListAllWithFilters(_ context.Context, _, _, _, _ string, groupID int64, _, _ string) ([]Account, error) {
	if groupID != 98 {
		return nil, ErrAccountNotFound
	}
	return r.stored, nil
}

func TestMediaSettlementAccount(t *testing.T) {
	ctx := context.Background()
	const fingerprint = "7f4747a7e099d3e8cb76200c300a5db7eca58de23067438bb3e995404c36f337"
	repo := &mediaSettlementRepo{stored: []Account{
		{ID: 344, Type: AccountTypeAPIKey, Schedulable: true, Credentials: map[string]any{"base_url": "https://provider.example", "api_key": "different"}},
		{ID: 1159, Type: AccountTypeAPIKey, Schedulable: false, Credentials: map[string]any{"base_url": "https://provider.example", "api_key": "fixture-key"}},
	}}
	svc := &OpenAIGatewayService{accountRepo: repo}
	// Current routing and group membership must not affect a completed task.
	account, err := svc.MediaSettlementAccount(ctx, 1159, 999, "mtask_done", "")
	require.NoError(t, err)
	require.Equal(t, int64(1159), account.ID)
	_, err = svc.MediaSettlementAccount(ctx, 999, 98, "mtask_legacy", fingerprint)
	require.ErrorIs(t, err, ErrAccountNotFound)
	account, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_legacy", fingerprint)
	require.NoError(t, err)
	require.Equal(t, int64(1159), account.ID)
	_, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_other", fingerprint)
	require.ErrorIs(t, err, ErrAccountNotFound)
	_, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_legacy", "")
	require.ErrorIs(t, err, ErrAccountNotFound)
	repo.stored[0].Credentials = repo.stored[1].Credentials
	_, err = svc.MediaSettlementAccount(ctx, 0, 98, "mtask_legacy", fingerprint)
	require.ErrorContains(t, err, "multiple accounts")
}
