//go:build integration

package repository

import (
	"context"
	"os"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAffiliateIdentityRules(t *testing.T) {
	for _, tc := range []struct {
		name        string
		left, right service.AffiliateIdentity
		blocked     bool
	}{
		{"same_device_changed_ip", service.AffiliateIdentity{DeviceHash: "same", IPHash: "one"}, service.AffiliateIdentity{DeviceHash: "same", IPHash: "two"}, true},
		{"fingerprint_and_ip", service.AffiliateIdentity{DeviceHash: "one", FingerprintHash: "browser", IPHash: "ip"}, service.AffiliateIdentity{DeviceHash: "two", FingerprintHash: "browser", IPHash: "ip"}, true},
		{"ip_alone", service.AffiliateIdentity{DeviceHash: "one", FingerprintHash: "a", IPHash: "ip"}, service.AffiliateIdentity{DeviceHash: "two", FingerprintHash: "b", IPHash: "ip"}, false},
		{"fingerprint_alone", service.AffiliateIdentity{DeviceHash: "one", FingerprintHash: "browser", IPHash: "a"}, service.AffiliateIdentity{DeviceHash: "two", FingerprintHash: "browser", IPHash: "b"}, false},
		{"missing_fingerprint_and_ip", service.AffiliateIdentity{DeviceHash: "one"}, service.AffiliateIdentity{DeviceHash: "two"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := testEntTx(t)
			ctx := dbent.NewTxContext(context.Background(), tx)
			client := tx.Client()
			repo := NewAffiliateRepository(client, integrationDB)
			inviter := mustCreateAffiliateWithdrawUser(t, client, "guard-inviter")
			invitee := mustCreateAffiliateWithdrawUser(t, client, "guard-invitee")
			require.NoError(t, repo.RecordAffiliateIdentity(ctx, inviter.ID, tc.left))
			require.NoError(t, repo.RecordAffiliateIdentity(ctx, invitee.ID, tc.right))
			first, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
			if tc.blocked {
				require.ErrorIs(t, err, service.ErrAffiliateSameUser)
				require.False(t, first)
				records, total, readErr := repo.ListAffiliateInviteRecords(ctx, service.AffiliateRecordFilter{Search: invitee.Email, Status: "blocked", Page: 1, PageSize: 20})
				require.NoError(t, readErr)
				require.EqualValues(t, 1, total)
				reason := "same_device"
				if tc.name == "fingerprint_and_ip" {
					reason = "fingerprint_ip"
				}
				require.Equal(t, reason, records[0].Reason)
				require.Equal(t, 0, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliates WHERE user_id=$1 AND inviter_id IS NOT NULL", invitee.ID))
			} else {
				require.NoError(t, err)
				require.True(t, first)
			}
		})
	}
}

func TestAffiliateRelationshipLifecycle(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "lifecycle-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "lifecycle-invitee")
	other := mustCreateAffiliateWithdrawUser(t, client, "lifecycle-other")
	first, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	require.True(t, first)
	_, err = repo.BindInviter(ctx, invitee.ID, other.ID)
	require.ErrorIs(t, err, service.ErrAffiliateAlreadyBound)
	_, err = repo.BindInviter(ctx, inviter.ID, invitee.ID)
	require.ErrorIs(t, err, service.ErrAffiliateCycle)
	applied, err := repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 2, 0, nil)
	require.NoError(t, err)
	require.True(t, applied)
	require.ErrorIs(t, repo.UnbindInviter(ctx, invitee.ID, other.ID), service.ErrAffiliateRelationshipChanged)
	require.NoError(t, repo.UnbindInviter(ctx, invitee.ID, inviter.ID))
	require.Equal(t, 0, querySingleInt(t, ctx, client, "SELECT aff_count FROM user_affiliates WHERE user_id=$1", inviter.ID))
	applied, err = repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 2, 0, nil)
	require.NoError(t, err)
	require.False(t, applied)
	first, err = repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	require.False(t, first, "rebind must not emit another first invitation reward")
	require.InDelta(t, 2, querySingleFloat(t, ctx, client, "SELECT aff_quota::double precision FROM user_affiliates WHERE user_id=$1", inviter.ID), 1e-8)
	records, total, err := repo.ListAffiliateInviteRecords(ctx, service.AffiliateRecordFilter{Search: invitee.Email, Page: 1, PageSize: 20, SortBy: "created_at", SortDesc: true, Status: "bound"})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, inviter.ID, records[0].InviterID)
	require.Equal(t, invitee.ID, records[0].InviteeID)
}

func TestAffiliateLegacyRelationshipAutomaticallyUnbound(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "legacy-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "legacy-invitee")
	_, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	applied, err := repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 2, 24, nil)
	require.NoError(t, err)
	require.True(t, applied)
	// Login on a previously shared device provides new evidence for a legacy relationship.
	require.NoError(t, repo.RecordAffiliateIdentity(ctx, inviter.ID, service.AffiliateIdentity{DeviceHash: "shared"}))
	require.NoError(t, repo.RecordAffiliateIdentity(ctx, invitee.ID, service.AffiliateIdentity{DeviceHash: "shared"}))
	summary, err := repo.EnsureUserAffiliate(ctx, invitee.ID)
	require.NoError(t, err)
	require.Nil(t, summary.InviterID)
	require.Equal(t, 1, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_relationship_logs WHERE invitee_id=$1 AND action='unbind' AND reason='same_device'", invitee.ID))
	require.InDelta(t, 2, querySingleFloat(t, ctx, client, "SELECT aff_frozen_quota::double precision FROM user_affiliates WHERE user_id=$1", inviter.ID), 1e-8)
	_, err = repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.ErrorIs(t, err, service.ErrAffiliateSameUser)
}

func TestAffiliateAccrualRechecksEvidence(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "accrual-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "accrual-invitee")
	_, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, `INSERT INTO user_affiliate_identities (user_id,device_hash) VALUES ($1,'same'),($2,'same')`, inviter.ID, invitee.ID)
	require.NoError(t, err)
	applied, err := repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 10, 0, nil)
	require.NoError(t, err)
	require.False(t, applied)
	require.Equal(t, 0, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_ledger WHERE user_id=$1", inviter.ID))
	summary, err := repo.EnsureUserAffiliate(ctx, invitee.ID)
	require.NoError(t, err)
	require.Nil(t, summary.InviterID)
}

func TestAffiliateNewBindingDoesNotRebateEarlierOrders(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "orders-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "orders-invitee")
	_, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	for _, tc := range []struct {
		name      string
		createdAt time.Time
		applied   bool
	}{
		{"old", time.Now().Add(-time.Hour), false},
		{"new", time.Now().Add(time.Hour), true},
	} {
		order, err := client.PaymentOrder.Create().SetUserID(invitee.ID).
			SetUserEmail(invitee.Email).SetUserName("test").SetAmount(10).SetPayAmount(10).
			SetRechargeCode("guard-" + tc.name).SetOutTradeNo("guard-" + tc.name).
			SetPaymentType("test").SetPaymentTradeNo("").SetClientIP("203.0.113.1").SetSrcHost("test").
			SetExpiresAt(time.Now().Add(2 * time.Hour)).SetCreatedAt(tc.createdAt).Save(ctx)
		require.NoError(t, err)
		applied, err := repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 2, 0, &order.ID)
		require.NoError(t, err)
		require.Equal(t, tc.applied, applied, tc.name)
	}
}

func TestAffiliateMigrationPreservesLegacyRelationships(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "migration-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "migration-invitee")
	_, err := repo.EnsureUserAffiliate(ctx, inviter.ID)
	require.NoError(t, err)
	_, err = repo.EnsureUserAffiliate(ctx, invitee.ID)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, `UPDATE user_affiliates SET inviter_id=$2, aff_quota=2, aff_frozen_quota=3, aff_history_quota=5 WHERE user_id=$1`, invitee.ID, inviter.ID)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/283_affiliate_identity_guard.sql")
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	require.Equal(t, 1, querySingleInt(t, ctx, client, `SELECT COUNT(*) FROM user_affiliates WHERE user_id=$1 AND inviter_id=$2 AND ever_bound=TRUE AND bound_at=created_at AND aff_quota=2 AND aff_frozen_quota=3 AND aff_history_quota=5`, invitee.ID, inviter.ID))
	_, err = client.ExecContext(ctx, `UPDATE user_affiliates SET bound_at=created_at+INTERVAL '1 hour' WHERE user_id=$1`, invitee.ID)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	require.Equal(t, 1, querySingleInt(t, ctx, client, `SELECT COUNT(*) FROM user_affiliates WHERE user_id=$1 AND bound_at=created_at+INTERVAL '1 hour'`, invitee.ID))
}

func TestAffiliatePendingAccrualAfterUnbindCannotCredit(t *testing.T) {
	ctx := context.Background()
	client := integrationEntClient
	repo := NewAffiliateRepository(client, integrationDB)
	inviter := mustCreateAffiliateWithdrawUser(t, client, "concurrent-inviter")
	invitee := mustCreateAffiliateWithdrawUser(t, client, "concurrent-invitee")
	_, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
	require.NoError(t, err)
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	txCtx := dbent.NewTxContext(ctx, tx)
	require.NoError(t, repo.UnbindInviter(txCtx, invitee.ID, inviter.ID))
	type accrualResult struct {
		applied bool
		err     error
	}
	result := make(chan accrualResult, 1)
	go func() {
		applied, err := repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 10, 0, nil)
		result <- accrualResult{applied, err}
	}()
	require.NoError(t, tx.Commit())
	select {
	case outcome := <-result:
		require.NoError(t, outcome.err)
		require.False(t, outcome.applied)
	case <-time.After(5 * time.Second):
		t.Fatal("pending rebate did not finish after relationship removal")
	}
	require.InDelta(t, 0, querySingleFloat(t, ctx, client, "SELECT aff_quota::double precision FROM user_affiliates WHERE user_id=$1", inviter.ID), 1e-8)
}
