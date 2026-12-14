package service

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const idleTrialPageSize = 20

// 用十进制字符串传输余额，保留数据库的 8 位小数精度。
type IdleTrialUser struct {
	UserID            int64      `json:"user_id"`
	Email             string     `json:"email"`
	Username          string     `json:"username"`
	Balance           string     `json:"balance"`
	Recovered         bool       `json:"recovered"`
	LastUsedAt        *time.Time `json:"last_used_at"`
	LastUsedPrecision string     `json:"last_used_precision"`
}

type IdleTrialBalances struct {
	Day             string          `json:"day"`
	CountedAt       *time.Time      `json:"counted_at"`
	RecoveredAt     *time.Time      `json:"recovered_at"`
	RecoveredAmount string          `json:"recovered_amount"`
	RecoveredCount  int64           `json:"recovered_count"`
	PoolBalance     string          `json:"pool_balance"`
	TotalBalance    string          `json:"total_balance"`
	Total           int64           `json:"total"`
	Page            int             `json:"page"`
	PageSize        int             `json:"page_size"`
	Items           []IdleTrialUser `json:"items"`
}

// 注册礼和手动试用通过 admin_balance 入账，历史备注包括拼写 trail。
// 余额没有逐笔核销记录。混有其他活动赠金时，只有全部未用才能分清试用部分。
// 统计和回收共用条件。只排除已经回收的试用发放记录，充值和其他奖励始终按全部历史核对。
const idleTrialSQL = `
WITH cutoff AS (SELECT NOW() - INTERVAL '360 hours' AS deadline), history AS (
    SELECT used_by, value, COALESCE(used_at, created_at) AS granted_at,
           type = 'admin_balance' AND (
               notes ~ '^抽奖活动: 新用户注册礼(-(上午场|下午场|晚间场))?( [+][0-9]+([.][0-9]+)?)?$'
               OR lower(trim(notes)) IN ('试用','试用金','试用余额','试用额度','trial','trail')
           ) AS trial,
           type = 'admin_balance' AND notes ~ '^(抽奖活动:|任务:|道具奖励|国庆活动|扶持马斯克)' AS reward
    FROM redeem_codes r
    WHERE status = 'used' AND type IN ('balance','admin_balance') AND value > 0
), credits AS (
    SELECT * FROM history r WHERE trial IS NOT TRUE OR NOT EXISTS (
        SELECT 1 FROM ember_snapshot_users h JOIN ember_snapshots s USING(day)
        WHERE h.user_id=r.used_by AND h.recovered AND s.recovered_at >= r.granted_at
    )
), grants AS (
    SELECT used_by, SUM(value) FILTER (WHERE trial) AS trial_amount, SUM(value) AS credited
    FROM credits
    GROUP BY used_by
    HAVING BOOL_OR(trial) AND BOOL_AND(COALESCE(trial OR reward, false))
       AND MAX(granted_at) <= (SELECT deadline FROM cutoff)
), candidates AS MATERIALIZED (
    SELECT u.id, u.balance AS account_balance, LEAST(u.balance, g.trial_amount) AS balance
    FROM grants g JOIN users u ON u.id = g.used_by
    WHERE u.deleted_at IS NULL AND u.role = 'user' AND u.balance > 0 AND u.total_recharged = 0 AND u.frozen_balance = 0
      AND u.balance <= g.credited AND (g.credited = g.trial_amount OR u.balance = g.credited)
      AND NOT EXISTS (SELECT 1 FROM payment_orders p WHERE p.user_id = u.id AND p.order_type = 'balance'
                      AND (p.paid_at IS NOT NULL OR p.status IN ('PAID','RECHARGING','COMPLETED','REFUND_REQUESTED','REFUNDING',
                          'REFUND_PENDING','PARTIALLY_REFUNDED','REFUNDED','REFUND_FAILED')))
      AND NOT EXISTS (SELECT 1 FROM user_affiliate_ledger a WHERE a.user_id = u.id AND a.action = 'transfer')
), candidate_keys AS MATERIALIZED (
    SELECT k.id,k.user_id,k.last_used_at FROM api_keys k JOIN candidates c ON c.id=k.user_id
), key_usage AS (
    -- 已删除的密钥也保留归属。按批次一次汇总，避免每个用户重复扫描历史计费表。
    SELECT user_id,MAX(used_at) AS used_at FROM (
        SELECT user_id,last_used_at AS used_at FROM candidate_keys
        UNION ALL
        SELECT k.user_id,MAX(b.created_at) FROM candidate_keys k JOIN usage_billing_dedup b ON b.api_key_id=k.id GROUP BY k.user_id
        UNION ALL
        SELECT k.user_id,MAX(b.created_at) FROM candidate_keys k JOIN usage_billing_dedup_archive b ON b.api_key_id=k.id GROUP BY k.user_id
    ) events GROUP BY user_id
), usage_times AS MATERIALIZED (
    SELECT c.*, GREATEST(k.used_at,(SELECT MAX(l.created_at) FROM usage_logs l WHERE l.user_id=c.id)) AS exact_at,
           h.hour_at, d.day_at
    FROM candidates c LEFT JOIN key_usage k ON k.user_id=c.id
    LEFT JOIN (SELECT user_id,MAX(bucket_start) AS hour_at FROM usage_dashboard_hourly_users GROUP BY user_id) h ON h.user_id=c.id
    LEFT JOIN (SELECT user_id,MAX(bucket_date)::timestamp AT TIME ZONE 'Asia/Shanghai' AS day_at
               FROM usage_dashboard_daily_users GROUP BY user_id) d ON d.user_id=c.id
), latest_usage AS (
    SELECT t.*,GREATEST(exact_at,hour_at,day_at) AS last_used_at FROM usage_times t
), eligible AS (
    SELECT id,account_balance,balance,last_used_at,
           CASE WHEN last_used_at IS NULL THEN 'none' WHEN last_used_at=exact_at THEN 'second'
                WHEN last_used_at=hour_at THEN 'hour' ELSE 'day' END AS last_used_precision
    FROM latest_usage CROSS JOIN cutoff
    -- 只剩整点或日期时，整个时间段都超过 15 天才可回收。
    WHERE last_used_at IS NULL OR CASE WHEN last_used_at=exact_at THEN exact_at <= deadline
        WHEN last_used_at=hour_at THEN hour_at + INTERVAL '1 hour' <= deadline
        ELSE day_at + INTERVAL '24 hours' <= deadline END
)`

// 00:10 之前仍属于上一统计日，避免跨日操作旧批次。
const emberDaySQL = `((now() AT TIME ZONE 'Asia/Shanghai') - interval '10 minutes')::date`

// 锁等待可能跨过 00:10，确认时以拿到锁后的时间为准。
var emberRecoveryDaySQL = strings.Replace(emberDaySQL, "now()", "statement_timestamp()", 1)

func snapshotIdleTrials(ctx context.Context, client *dbent.Client) error {
	tx, err := client.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 串行化统计和回收，只有首次创建本日批次的进程执行统计。
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(82703460411)`); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ember_snapshots(day) VALUES (`+emberDaySQL+`) ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, idleTrialSQL+`, inserted AS (
        INSERT INTO ember_snapshot_users(day,user_id,amount,account_balance,last_used_at,last_used_precision)
        SELECT `+emberDaySQL+`,id,balance,account_balance,last_used_at,last_used_precision FROM eligible RETURNING amount
    ) UPDATE ember_snapshots SET (total,amount)=(SELECT COUNT(*),COALESCE(SUM(amount),0) FROM inserted)
      WHERE day=`+emberDaySQL)
	if err != nil {
		return err
	}
	// 仅留最近一次待处理名单和已回收凭据。
	if _, err = tx.ExecContext(ctx, `DELETE FROM ember_snapshot_users WHERE day < `+emberDaySQL+` AND NOT recovered`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *adminServiceImpl) GetIdleTrialBalances(ctx context.Context, page int) (*IdleTrialBalances, error) {
	limit, offset := 0, int64(0)
	if page > 0 {
		limit, offset = idleTrialPageSize, int64(page-1)*idleTrialPageSize
	}
	rows, err := s.entClient.QueryContext(ctx, `SELECT p.balance::text, COALESCE(to_char(s.day,'YYYY-MM-DD'),''), s.counted_at, s.recovered_at,
        COALESCE(s.total,0),COALESCE(s.amount,0)::text,COALESCE(s.recovered_count,0),COALESCE(s.recovered_amount,0)::text,
        COALESCE(d.user_id,0),COALESCE(u.email,''),COALESCE(u.username,''),COALESCE(d.amount,0)::text,COALESCE(d.recovered,false),
        d.last_used_at,COALESCE(d.last_used_precision,'')
        FROM ember_pool p LEFT JOIN ember_snapshots s ON s.day=`+emberDaySQL+`
        LEFT JOIN LATERAL (SELECT user_id,amount,recovered,last_used_at,last_used_precision FROM ember_snapshot_users WHERE day=s.day
          ORDER BY amount DESC,user_id LIMIT $1 OFFSET $2) d ON true
        LEFT JOIN users u ON u.id=d.user_id AND u.deleted_at IS NULL
        WHERE p.id=1 ORDER BY d.amount DESC,d.user_id`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &IdleTrialBalances{Page: page, PageSize: idleTrialPageSize, Items: make([]IdleTrialUser, 0, limit)}
	for rows.Next() {
		var user IdleTrialUser
		if err := rows.Scan(&out.PoolBalance, &out.Day, &out.CountedAt, &out.RecoveredAt, &out.Total, &out.TotalBalance, &out.RecoveredCount, &out.RecoveredAmount, &user.UserID, &user.Email, &user.Username, &user.Balance, &user.Recovered, &user.LastUsedAt, &user.LastUsedPrecision); err != nil {
			return nil, err
		}
		if user.UserID != 0 {
			out.Items = append(out.Items, user)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.PoolBalance == "" {
		return nil, sql.ErrNoRows
	}
	return out, nil
}

// 只允许处理确认时看到的批次。已消费、充值、冻结或余额变化的用户整户跳过。
func (s *adminServiceImpl) RecoverIdleTrials(ctx context.Context, day string, operator int64) error {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(82703460411)`); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE ember_snapshots SET operator_id=$1,recovered_at=statement_timestamp()
        WHERE day=`+emberRecoveryDaySQL+` AND day=$2::date AND recovered_at IS NULL AND amount>0`, operator, day)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return infraerrors.Conflict("EMBER_SNAPSHOT_STALE", "本批次已处理或已过期，请刷新统计。")
	}
	// 所有资金操作先锁奖池，再按用户 ID 顺序锁账户。锁定后在新语句中复核。
	if _, err = tx.ExecContext(ctx, `SELECT id FROM ember_pool WHERE id=1 FOR UPDATE`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT u.id FROM users u JOIN ember_snapshot_users d ON u.id=d.user_id
        WHERE d.day=$1 ORDER BY u.id FOR UPDATE OF u`, day); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, idleTrialSQL+`, debits AS (
        UPDATE users u SET balance=u.balance-d.amount,updated_at=now()
        FROM ember_snapshot_users d JOIN eligible e ON e.id=d.user_id
        WHERE d.day=$1 AND d.user_id=u.id AND e.balance=d.amount AND u.balance=d.account_balance
        RETURNING u.id,d.amount
    ), receipts AS (
        INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes)
        SELECT replace(gen_random_uuid()::text,'-',''),'admin_balance',-amount,'used',id,now(),'余烬回响 · 闲置试用余额回收' FROM debits
    ) UPDATE ember_snapshot_users d SET recovered=true FROM debits WHERE d.day=$1 AND d.user_id=debits.id RETURNING d.user_id`, day)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	res, err = tx.ExecContext(ctx, `WITH settled AS (
        UPDATE ember_snapshots SET (recovered_count,recovered_amount)=(SELECT count(*),coalesce(sum(amount),0)
            FROM ember_snapshot_users WHERE day=$1 AND recovered) WHERE day=$1 RETURNING recovered_amount
    ) UPDATE ember_pool SET balance=balance+settled.recovered_amount FROM settled WHERE id=1`, day)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return sql.ErrNoRows
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	for _, id := range ids {
		if s.billingCacheService != nil {
			_ = s.billingCacheService.InvalidateUserBalance(cacheCtx, id)
		}
		if s.authCacheInvalidator != nil {
			s.authCacheInvalidator.InvalidateAuthCacheByUserID(cacheCtx, id)
		}
	}
	slog.Info("ember recovery committed", "day", day, "admin", operator, "users", len(ids))
	return nil
}
