package repository

import (
	"context"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const affiliateIdentityReasonSQL = `CASE
    WHEN %[1]s = %[2]s THEN 'same_account'
    WHEN EXISTS (
        SELECT 1 FROM user_affiliate_identities a
        JOIN user_affiliate_identities b ON b.user_id = %[1]s
        WHERE a.user_id = %[2]s AND a.device_hash = b.device_hash AND a.device_hash <> ''
            AND a.last_seen_at > NOW() - INTERVAL '180 days' AND b.last_seen_at > NOW() - INTERVAL '180 days'
    ) THEN 'same_device'
    WHEN EXISTS (
        SELECT 1 FROM user_affiliate_identities a
        JOIN user_affiliate_identities b ON b.user_id = %[1]s
        WHERE a.user_id = %[2]s AND a.fingerprint_hash <> '' AND a.ip_hash <> ''
            AND a.fingerprint_hash = b.fingerprint_hash AND a.ip_hash = b.ip_hash
            AND a.last_seen_at > NOW() - INTERVAL '30 days' AND b.last_seen_at > NOW() - INTERVAL '30 days'
    ) THEN 'fingerprint_ip'
    WHEN EXISTS (
        SELECT 1 FROM user_affiliate_verified_identities a
        JOIN user_affiliate_verified_identities b ON b.identity_hash = a.identity_hash AND b.user_id = %[1]s
        WHERE a.user_id = %[2]s
    ) THEN 'shared_identity'
    ELSE '' END`

// Serialize relationship changes and identity checks, including concurrent registrations.
func lockAffiliateRelationships(ctx context.Context, client *dbent.Client) error {
	_, err := client.ExecContext(ctx, "SELECT pg_advisory_xact_lock(734021983)")
	return err
}

func affiliateSameUserReason(ctx context.Context, client *dbent.Client, userID, inviterID int64) (string, error) {
	rows, err := client.QueryContext(ctx, "SELECT "+fmt.Sprintf(affiliateIdentityReasonSQL, "$2::bigint", "$1::bigint"), userID, inviterID)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return "", fmt.Errorf("read affiliate identity match: %v", rows.Err())
	}
	var reason string
	if err := rows.Scan(&reason); err != nil {
		return "", err
	}
	return reason, rows.Err()
}

func (r *affiliateRepository) RecordAffiliateIdentity(ctx context.Context, userID int64, identity service.AffiliateIdentity) error {
	if identity.DeviceHash == "" {
		return nil
	}
	return r.withTx(ctx, func(ctx context.Context, client *dbent.Client) error {
		if err := lockAffiliateRelationships(ctx, client); err != nil {
			return err
		}
		_, err := client.ExecContext(ctx, `INSERT INTO user_affiliate_identities
            (user_id, device_hash, fingerprint_hash, ip_hash) VALUES ($1,$2,$3,$4)
            ON CONFLICT (user_id,device_hash,fingerprint_hash,ip_hash)
            DO UPDATE SET last_seen_at = NOW()`, userID, identity.DeviceHash, identity.FingerprintHash, identity.IPHash)
		if err != nil {
			return err
		}
		if _, err := client.ExecContext(ctx, `DELETE FROM user_affiliate_identities WHERE user_id = $1 AND last_seen_at < NOW() - INTERVAL '180 days'`, userID); err != nil {
			return err
		}
		rows, err := client.QueryContext(ctx, `SELECT user_id, inviter_id, reason FROM (
            SELECT user_id, inviter_id, `+fmt.Sprintf(affiliateIdentityReasonSQL, "ua.inviter_id", "ua.user_id")+` AS reason
            FROM user_affiliates ua WHERE inviter_id IS NOT NULL AND (user_id = $1 OR inviter_id = $1)
        ) matches WHERE reason <> '' ORDER BY user_id`, userID)
		if err != nil {
			return err
		}
		type matchedPair struct {
			inviteeID, inviterID int64
			reason               string
		}
		var pairs []matchedPair
		for rows.Next() {
			var pair matchedPair
			if err := rows.Scan(&pair.inviteeID, &pair.inviterID, &pair.reason); err != nil {
				_ = rows.Close()
				return err
			}
			pairs = append(pairs, pair)
		}
		scanErr := rows.Err()
		closeErr := rows.Close()
		if scanErr != nil {
			return scanErr
		}
		if closeErr != nil {
			return closeErr
		}
		for _, pair := range pairs {
			if err := unbindAffiliate(ctx, client, pair.inviteeID, pair.inviterID, pair.reason); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *affiliateRepository) UnbindInviter(ctx context.Context, userID, inviterID int64) error {
	return r.withTx(ctx, func(ctx context.Context, client *dbent.Client) error {
		if err := lockAffiliateRelationships(ctx, client); err != nil {
			return err
		}
		return unbindAffiliate(ctx, client, userID, inviterID, "admin")
	})
}

func unbindAffiliate(ctx context.Context, client *dbent.Client, userID, inviterID int64, reason string) error {
	result, err := client.ExecContext(ctx, `UPDATE user_affiliates SET inviter_id = NULL, bound_at = NULL, updated_at = NOW()
        WHERE user_id = $1 AND inviter_id = $2`, userID, inviterID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrAffiliateRelationshipChanged
	}
	if _, err := client.ExecContext(ctx, `UPDATE user_affiliates SET aff_count = GREATEST(aff_count - 1, 0), updated_at = NOW()
        WHERE user_id = $1`, inviterID); err != nil {
		return err
	}
	_, err = client.ExecContext(ctx, `INSERT INTO user_affiliate_relationship_logs (invitee_id,inviter_id,action,reason)
        VALUES ($1,$2,'unbind',$3)`, userID, inviterID, reason)
	return err
}

// The boolean reports first-ever binding, so re-establishing a relationship cannot grant another signup reward.
func (r *affiliateRepository) bindInviterGuarded(ctx context.Context, userID, inviterID int64) (bool, error) {
	var first bool
	var denied error
	err := r.withTx(ctx, func(ctx context.Context, client *dbent.Client) error {
		if err := lockAffiliateRelationships(ctx, client); err != nil {
			return err
		}
		reason, err := affiliateSameUserReason(ctx, client, userID, inviterID)
		if err != nil {
			return err
		}
		if reason != "" {
			// Commit the rejection record before returning a business error.
			_, err := client.ExecContext(ctx, `INSERT INTO user_affiliate_relationship_logs (invitee_id,inviter_id,action,reason)
                VALUES ($1,$2,'blocked',$3)`, userID, inviterID, reason)
			denied = service.ErrAffiliateSameUser
			return err
		}
		rows, err := client.QueryContext(ctx, `SELECT COUNT(*) FROM users WHERE id IN ($1,$2) AND status = 'active' AND deleted_at IS NULL`, userID, inviterID)
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			_ = rows.Close()
			return service.ErrUserNotFound
		}
		err = rows.Scan(&count)
		closeErr := rows.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if count != 2 {
			return service.ErrUserNotFound
		}
		for _, id := range []int64{userID, inviterID} {
			if _, err := ensureUserAffiliateWithClient(ctx, client, id); err != nil {
				return err
			}
		}
		rows, err = client.QueryContext(ctx, `WITH RECURSIVE ancestors(user_id, inviter_id) AS (
            SELECT user_id, inviter_id FROM user_affiliates WHERE user_id = $2
            UNION SELECT ua.user_id, ua.inviter_id FROM user_affiliates ua JOIN ancestors a ON ua.user_id = a.inviter_id
        ) SELECT EXISTS (SELECT 1 FROM ancestors WHERE user_id = $1)`, userID, inviterID)
		if err != nil {
			return err
		}
		var cycle bool
		if !rows.Next() {
			_ = rows.Close()
			return fmt.Errorf("read affiliate cycle")
		}
		err = rows.Scan(&cycle)
		closeErr = rows.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if cycle {
			return service.ErrAffiliateCycle
		}
		rows, err = client.QueryContext(ctx, `SELECT NOT ever_bound FROM user_affiliates WHERE user_id = $1`, userID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			_ = rows.Close()
			return service.ErrUserNotFound
		}
		err = rows.Scan(&first)
		closeErr = rows.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		result, err := client.ExecContext(ctx, `UPDATE user_affiliates SET inviter_id=$2, bound_at=NOW(), ever_bound=TRUE, updated_at=NOW()
            WHERE user_id=$1 AND inviter_id IS NULL`, userID, inviterID)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return service.ErrAffiliateAlreadyBound
		}
		if _, err = client.ExecContext(ctx, `UPDATE user_affiliates SET aff_count=aff_count+1, updated_at=NOW() WHERE user_id=$1`, inviterID); err != nil {
			return err
		}
		_, err = client.ExecContext(ctx, `INSERT INTO user_affiliate_relationship_logs (invitee_id,inviter_id,action,reason)
            VALUES ($1,$2,'bind','validated')`, userID, inviterID)
		return err
	})
	if err != nil {
		return false, err
	}
	return first, denied
}

// Recheck inside the same transaction as the money write; unbinding cannot race a rebate.
func validateAffiliateAccrual(ctx context.Context, client *dbent.Client, userID, inviterID int64, sourceOrderID *int64) (bool, error) {
	if err := lockAffiliateRelationships(ctx, client); err != nil {
		return false, err
	}
	rows, err := client.QueryContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_affiliates ua
        WHERE ua.user_id=$1 AND ua.inviter_id=$2 AND ($3::bigint IS NULL OR EXISTS (
            SELECT 1 FROM payment_orders po WHERE po.id=$3 AND po.user_id=$1 AND po.created_at >= ua.bound_at)))`, userID, inviterID, nullableInt64Arg(sourceOrderID))
	if err != nil {
		return false, err
	}
	var valid bool
	if !rows.Next() {
		_ = rows.Close()
		return false, fmt.Errorf("read affiliate relationship")
	}
	err = rows.Scan(&valid)
	closeErr := rows.Close()
	if err != nil || !valid {
		return false, err
	}
	if closeErr != nil {
		return false, closeErr
	}
	reason, err := affiliateSameUserReason(ctx, client, userID, inviterID)
	if err != nil {
		return false, err
	}
	if reason != "" {
		return false, unbindAffiliate(ctx, client, userID, inviterID, reason)
	}
	return true, nil
}
