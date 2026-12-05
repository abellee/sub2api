package repository

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Active relationships appear once; removal and rejection records remain after re-binding or user deletion.
const affiliateInviteRecordsJoin = `
FROM (
    SELECT -user_id AS record_id, user_id AS invitee_id, inviter_id,
           'bound'::text AS status,
           CASE WHEN EXISTS (SELECT 1 FROM user_affiliate_relationship_logs log
               WHERE log.invitee_id=ua.user_id AND log.inviter_id=ua.inviter_id AND log.action='bind')
               THEN 'validated' ELSE 'legacy' END AS reason,
           COALESCE(bound_at, created_at) AS created_at
    FROM user_affiliates ua WHERE inviter_id IS NOT NULL
    UNION ALL
    SELECT id AS record_id, invitee_id, inviter_id,
           CASE action WHEN 'unbind' THEN 'unbound' ELSE 'blocked' END AS status, reason, created_at
    FROM user_affiliate_relationship_logs WHERE action IN ('unbind','blocked')
) records
LEFT JOIN users inviter ON inviter.id = records.inviter_id
LEFT JOIN users invitee ON invitee.id = records.invitee_id
LEFT JOIN user_affiliates inviter_aff ON inviter_aff.user_id = records.inviter_id
`

func (r *affiliateRepository) ListAffiliateInviteRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateInviteRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "records.created_at", []string{
		"inviter.email", "inviter.username", "invitee.email", "invitee.username",
		"records.inviter_id::text", "records.invitee_id::text", "inviter_aff.aff_code",
	})
	if filter.Status != "" {
		separator := " WHERE "
		if where != "" {
			separator = " AND "
		}
		args = append(args, filter.Status)
		where += separator + fmt.Sprintf("records.status = $%d", len(args))
	}
	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+affiliateInviteRecordsJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}
	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"inviter": "inviter.email", "invitee": "invitee.email", "aff_code": "inviter_aff.aff_code",
		"total_rebate": "total_rebate", "created_at": "records.created_at", "status": "records.status",
	}, "records.created_at")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT records.record_id, records.status, records.reason,
       records.inviter_id, COALESCE(inviter.email,''), COALESCE(inviter.username,''),
       records.invitee_id, COALESCE(invitee.email,''), COALESCE(invitee.username,''),
       COALESCE(inviter_aff.aff_code,''),
       COALESCE((SELECT SUM(amount) FROM user_affiliate_ledger
           WHERE user_id=records.inviter_id AND source_user_id=records.invitee_id AND action='accrue'),0)::double precision AS total_rebate,
       records.created_at
`+affiliateInviteRecordsJoin+where+"\n"+orderBy+`, records.record_id DESC
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.AffiliateInviteRecord, 0)
	for rows.Next() {
		var item service.AffiliateInviteRecord
		if err := rows.Scan(&item.RecordID, &item.Status, &item.Reason,
			&item.InviterID, &item.InviterEmail, &item.InviterUsername,
			&item.InviteeID, &item.InviteeEmail, &item.InviteeUsername,
			&item.AffCode, &item.TotalRebate, &item.CreatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}
