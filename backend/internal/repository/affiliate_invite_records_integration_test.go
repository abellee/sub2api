//go:build integration

package repository

import (
	"context"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAffiliateBlockedRecordCommitsDespiteRejection(t *testing.T) {
	ctx := context.Background()
	client := integrationEntClient
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "blocked-persist-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "blocked-persist-invitee")
	for _, id := range []int64{inviter.ID, invitee.ID} {
		require.NoError(t, repo.RecordAffiliateIdentity(ctx, id, service.AffiliateIdentity{DeviceHash: "blocked-persist-shared"}))
	}
	first, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.ErrorIs(t, err, service.ErrAffiliateSameUser)
	require.False(t, first)
	records, total, err := repo.ListAffiliateInviteRecords(ctx, service.AffiliateRecordFilter{
		Search: invitee.Email, Status: "blocked", Page: 1, PageSize: 20,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, "blocked", records[0].Status)
	require.Equal(t, "same_device", records[0].Reason)
	require.Equal(t, inviter.ID, records[0].InviterID)
	require.Equal(t, invitee.ID, records[0].InviteeID)
	require.Positive(t, records[0].RecordID)
}

func TestAffiliateInviteRecordsRetainRemovalAndRejectionAfterRebind(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "records-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "records-invitee")
	_, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	require.NoError(t, repo.UnbindInviter(ctx, invitee.ID, inviter.ID))
	_, err = client.ExecContext(ctx, `INSERT INTO user_affiliate_relationship_logs (invitee_id,inviter_id,action,reason)
        VALUES ($1,$2,'blocked','fingerprint_ip')`, invitee.ID, inviter.ID)
	require.NoError(t, err)
	_, err = repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)

	filter := service.AffiliateRecordFilter{Search: invitee.Email, Page: 1, PageSize: 20, SortDesc: true}
	records, total, err := repo.ListAffiliateInviteRecords(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 3, total, "rebind must not remove history or duplicate the active relationship")
	require.Len(t, records, 3)
	for _, tc := range []struct{ status, reason string }{{"bound", "validated"}, {"unbound", "admin"}, {"blocked", "fingerprint_ip"}} {
		filter.Status = tc.status
		items, count, err := repo.ListAffiliateInviteRecords(ctx, filter)
		require.NoError(t, err)
		require.EqualValues(t, 1, count)
		require.Len(t, items, 1)
		require.Equal(t, tc.status, items[0].Status)
		require.Equal(t, tc.reason, items[0].Reason)
	}
	filter.Status = ""
	filter.PageSize = 1
	seen := map[int64]bool{}
	for page := 1; page <= 3; page++ {
		filter.Page = page
		items, count, err := repo.ListAffiliateInviteRecords(ctx, filter)
		require.NoError(t, err)
		require.EqualValues(t, 3, count)
		require.Len(t, items, 1)
		require.False(t, seen[items[0].RecordID], "pagination must not repeat records with the same timestamp")
		seen[items[0].RecordID] = true
	}
}

func TestAffiliateInviteRecordsKeepLegacyReasonsAndDeletedUsers(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	_, err := client.ExecContext(ctx, `INSERT INTO user_affiliate_relationship_logs (invitee_id,inviter_id,action,reason)
        VALUES (900000001,900000002,'unbind','same_user')`)
	require.NoError(t, err)
	records, total, err := repo.ListAffiliateInviteRecords(ctx, service.AffiliateRecordFilter{
		Search: "900000001", Status: "unbound", Page: 1, PageSize: 20,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, "same_user", records[0].Reason)
	require.EqualValues(t, 900000001, records[0].InviteeID)
	require.Empty(t, records[0].InviteeEmail)
	require.Empty(t, records[0].InviterEmail)
}

func TestAffiliateSameAccountRejectionHasReason(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	user := mustCreateAffiliateWithdrawUser(t, client, "same-account-record")
	err := service.NewAffiliateService(repo, nil, nil, nil).AdminBindInviter(ctx, user.ID, user.ID)
	require.ErrorIs(t, err, service.ErrAffiliateSameUser)
	records, total, err := repo.ListAffiliateInviteRecords(ctx, service.AffiliateRecordFilter{Search: user.Email, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, "same_account", records[0].Reason)
}
