//go:build integration

package repository

import (
	"context"
	"os"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAffiliateVerifiedIdentityAcrossBrowsers(t *testing.T) {
	for _, tc := range []struct {
		name, firstProvider, secondProvider, firstKey, secondKey, secondSubject string
		blocked                                                                 bool
	}{
		{"same_account_after_unbinding", "github", "github", "github", "github", "42", true},
		{"different_provider", "github", "google", "github", "google", "42", false},
		{"different_oidc_issuer", "oidc", "oidc", "https://id.one", "https://id.two", "42", false},
		{"different_subject", "github", "github", "github", "github", "43", false},
		{"email_is_not_proof", "email", "email", "email", "email", "42", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := testEntTx(t)
			ctx := dbent.NewTxContext(context.Background(), tx)
			client := tx.Client()
			repo := NewAffiliateRepository(client, integrationDB)
			inviter := mustCreateAffiliateWithdrawUser(t, client, "verified-inviter")
			invitee := mustCreateAffiliateWithdrawUser(t, client, "verified-invitee")
			identity, err := client.AuthIdentity.Create().SetUserID(inviter.ID).
				SetProviderType(tc.firstProvider).SetProviderKey(tc.firstKey).SetProviderSubject("42").
				SetVerifiedAt(time.Now()).Save(ctx)
			require.NoError(t, err)
			// Removing a login binding must not erase the invitation evidence.
			require.NoError(t, client.AuthIdentity.DeleteOneID(identity.ID).Exec(ctx))
			_, err = client.AuthIdentity.Create().SetUserID(invitee.ID).
				SetProviderType(tc.secondProvider).SetProviderKey(tc.secondKey).SetProviderSubject(tc.secondSubject).
				SetVerifiedAt(time.Now()).Save(ctx)
			require.NoError(t, err)
			require.NoError(t, repo.RecordAffiliateIdentity(ctx, inviter.ID, service.AffiliateIdentity{DeviceHash: "chrome", FingerprintHash: "chrome", IPHash: "one"}))
			require.NoError(t, repo.RecordAffiliateIdentity(ctx, invitee.ID, service.AffiliateIdentity{DeviceHash: "firefox", FingerprintHash: "firefox", IPHash: "two"}))
			first, err := repo.BindInviter(ctx, invitee.ID, inviter.ID)
			if tc.blocked {
				require.ErrorIs(t, err, service.ErrAffiliateSameUser)
				require.False(t, first)
				records, total, readErr := repo.ListAffiliateInviteRecords(ctx, service.AffiliateRecordFilter{Search: invitee.Email, Status: "blocked", Page: 1, PageSize: 20})
				require.NoError(t, readErr)
				require.EqualValues(t, 1, total)
				require.Equal(t, "shared_identity", records[0].Reason)
			} else {
				require.NoError(t, err)
				require.True(t, first)
			}
		})
	}
}

func TestAffiliateVerifiedIdentityChangesRecheckExistingRelationships(t *testing.T) {
	for _, checkpoint := range []string{"profile", "rebate"} {
		t.Run(checkpoint, func(t *testing.T) {
			tx := testEntTx(t)
			ctx := dbent.NewTxContext(context.Background(), tx)
			client := tx.Client()
			repo := NewAffiliateRepository(client, integrationDB)
			inviter := mustCreateAffiliateWithdrawUser(t, client, "verified-old-inviter")
			invitee := mustCreateAffiliateWithdrawUser(t, client, "verified-old-invitee")
			identity, err := client.AuthIdentity.Create().SetUserID(inviter.ID).
				SetProviderType("github").SetProviderKey("github").SetProviderSubject("42").Save(ctx)
			require.NoError(t, err)
			_, err = repo.BindInviter(ctx, invitee.ID, inviter.ID)
			require.NoError(t, err)
			// This also covers ownership changes made through administrative binding paths.
			require.NoError(t, client.AuthIdentity.UpdateOneID(identity.ID).SetUserID(invitee.ID).Exec(ctx))
			if checkpoint == "profile" {
				require.NoError(t, repo.RecordAffiliateIdentity(ctx, invitee.ID, service.AffiliateIdentity{DeviceHash: "other-browser"}))
			} else {
				applied, err := repo.AccrueQuota(ctx, inviter.ID, invitee.ID, 10, 0, nil)
				require.NoError(t, err)
				require.False(t, applied)
			}
			summary, err := repo.EnsureUserAffiliate(ctx, invitee.ID)
			require.NoError(t, err)
			require.Nil(t, summary.InviterID)
			require.InDelta(t, 0, querySingleFloat(t, ctx, client, "SELECT aff_quota::double precision FROM user_affiliates WHERE user_id=$1", inviter.ID), 1e-8)
		})
	}
}

func TestAffiliateVerifiedIdentityUserDeletion(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	user := mustCreateAffiliateWithdrawUser(t, client, "verified-delete")
	_, err := client.AuthIdentity.Create().SetUserID(user.ID).
		SetProviderType("github").SetProviderKey("github").SetProviderSubject("42").Save(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID))
	require.NoError(t, client.User.DeleteOneID(user.ID).Exec(ctx))
	require.Equal(t, 1, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID), "soft deletion retains the account and its evidence")
	require.NoError(t, client.User.DeleteOneID(user.ID).Exec(mixins.SkipSoftDelete(ctx)))
	require.Equal(t, 0, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID))
}

func TestAffiliateVerifiedIdentityRollsBackWithBinding(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	user := mustCreateAffiliateWithdrawUser(t, client, "verified-rollback")
	_, err := client.AuthIdentity.Create().SetUserID(user.ID).
		SetProviderType("google").SetProviderKey("google").SetProviderSubject("42").Save(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID))
	require.NoError(t, tx.Rollback())
	require.Equal(t, 0, querySingleInt(t, context.Background(), integrationEntClient, "SELECT COUNT(*) FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID))
}

func TestAffiliateVerifiedIdentityMigrationBackfill(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	user := mustCreateAffiliateWithdrawUser(t, client, "verified-backfill")
	_, err := client.AuthIdentity.Create().SetUserID(user.ID).
		SetProviderType("google").SetProviderKey("google").SetProviderSubject("42").Save(ctx)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "DELETE FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/284_affiliate_verified_identities.sql")
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		_, err = client.ExecContext(ctx, string(migration))
		require.NoError(t, err)
		require.Equal(t, 1, querySingleInt(t, ctx, client, "SELECT COUNT(*) FROM user_affiliate_verified_identities WHERE user_id=$1", user.ID))
	}
}
