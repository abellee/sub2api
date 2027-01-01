package repository

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *groupRepository) ObserveSyncIsolation(ctx context.Context, keyID, userID, groupID int64, stream bool, observedAt time.Time) (int64, bool, error) {
	return r.observeIsolation(ctx, keyID, userID, groupID, false, func(window *service.SyncIsolationWindow, source *dbent.Group) {
		window.Observe(observedAt, stream, true)
	})
}

func (r *groupRepository) ObserveCacheMissIsolation(ctx context.Context, keyID, userID, groupID int64, tokens service.CacheMissUsage) (int64, bool, error) {
	return r.observeIsolation(ctx, keyID, userID, groupID, true, func(window *service.SyncIsolationWindow, source *dbent.Group) {
		window.ObserveCacheMiss(tokens, source.CacheMissIsolationInputTokens, source.CacheMissIsolationRequests, source.CacheMissRecoveryRate, source.CacheMissRecoveryRequests)
	})
}

func (r *groupRepository) observeIsolation(ctx context.Context, keyID, userID, groupID int64, usage bool, observe func(*service.SyncIsolationWindow, *dbent.Group)) (int64, bool, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	current, err := client.Group.Query().Where(group.IDEQ(groupID)).Only(ctx)
	if err != nil {
		return 0, false, err
	}
	sourceID := current.ID
	if current.SyncIsolationSourceGroupID > 0 {
		sourceID = current.SyncIsolationSourceGroupID
	}
	// Creation also updates the source's rate links; take the write lock up front.
	source, err := client.Group.Query().Where(group.IDEQ(sourceID)).ForUpdate().Only(ctx)
	if err != nil {
		return 0, false, err
	}
	if (usage && !source.CacheMissIsolationEnabled) || (!usage && !source.SyncIsolationEnabled) {
		return groupID, false, tx.Commit()
	}
	// A per-user/source row serializes requests from different keys and replicas.
	if _, err = client.ExecContext(ctx, `INSERT INTO sync_isolation_windows (user_id, group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, sourceID); err != nil {
		return 0, false, err
	}
	var raw []byte
	if err = scanSingleRow(ctx, client, `SELECT state FROM sync_isolation_windows WHERE user_id=$1 AND group_id=$2 FOR UPDATE`, []any{userID, sourceID}, &raw); err != nil {
		return 0, false, err
	}
	key, err := client.APIKey.Query().Where(apikey.IDEQ(keyID), apikey.UserIDEQ(userID)).Only(ctx)
	if err != nil {
		return 0, false, err
	}
	var actual *dbent.Group
	if key.AggregateConfig != nil {
		if !slices.Contains(key.AggregateConfig.GroupIDs, sourceID) && !slices.Contains(key.AggregateConfig.GroupIDs, current.ID) {
			return 0, false, tx.Commit()
		}
		actual = current
	} else {
		if key.GroupID == nil {
			return 0, false, tx.Commit()
		}
		actual, err = client.Group.Get(ctx, *key.GroupID)
		if err != nil {
			return 0, false, err
		}
	}
	if actual.ID != sourceID && actual.SyncIsolationSourceGroupID != sourceID {
		// An administrator moved this key to an unrelated group while auth was cached.
		return actual.ID, false, tx.Commit()
	}
	// Permissions may have changed after the request queued this observation.
	var allowed bool
	if err = scanSingleRow(ctx, client, `SELECT
		(g.subscription_type='subscription' OR (NOT g.is_exclusive AND NOT u.restrict_public_groups)
		 OR EXISTS (SELECT 1 FROM user_allowed_groups WHERE user_id=u.id AND group_id=g.id FOR SHARE))
		AND ($3=g.id OR EXISTS (SELECT 1 FROM user_allowed_groups WHERE user_id=u.id AND group_id=$3 FOR SHARE))
		FROM users u JOIN groups g ON g.id=$2
		WHERE u.id=$1 AND u.deleted_at IS NULL AND u.status='active'
		AND g.deleted_at IS NULL AND g.status='active' FOR SHARE OF u`, []any{userID, sourceID, actual.ID}, &allowed); err != nil {
		return 0, false, err
	}
	if !allowed {
		return actual.ID, false, tx.Commit()
	}
	var window service.SyncIsolationWindow
	if err = json.Unmarshal(raw, &window); err != nil {
		return 0, false, err
	}
	wasSync := window.Isolated
	observe(&window, source)
	targetID := sourceID
	// Keep the sync destination ready if both rules apply and cache isolation is turned off.
	if window.Isolated && (!window.CacheMissIsolated || !wasSync) {
		targetID, err = ensureIsolationGroup(ctx, client, source, userID, false)
		if err != nil {
			return 0, false, err
		}
	}
	if window.CacheMissIsolated {
		targetID, err = ensureIsolationGroup(ctx, client, source, userID, true)
		if err != nil {
			return 0, false, err
		}
	}
	// Move this user's corresponding keys only; preserve all other key fields.
	result, err := client.ExecContext(ctx, `UPDATE api_keys SET group_id=$3, updated_at=NOW()
		WHERE user_id=$1 AND deleted_at IS NULL AND aggregate_config IS NULL AND group_id<>$3
		AND (group_id=$2 OR group_id IN (SELECT id FROM groups WHERE sync_isolation_source_group_id=$2))`, userID, sourceID, targetID)
	if err != nil {
		return 0, false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	raw, err = json.Marshal(window)
	if err != nil {
		return 0, false, err
	}
	if _, err = client.ExecContext(ctx, `UPDATE sync_isolation_windows SET state=$3, updated_at=NOW() WHERE user_id=$1 AND group_id=$2`, userID, sourceID, raw); err != nil {
		return 0, false, err
	}
	return targetID, count > 0, tx.Commit()
}

// Aggregate keys keep their user-selected member IDs. Resolve isolation per
// request instead of moving the default group of the whole key.
func (r *groupRepository) AggregateIsolationTarget(ctx context.Context, userID int64, source *service.Group) (*service.Group, error) {
	var id int64
	err := scanSingleRow(ctx, r.sql, `SELECT COALESCE((
		SELECT child.id FROM sync_isolation_windows w
		JOIN groups child ON child.sync_isolation_source_group_id=w.group_id
		WHERE w.user_id=$1 AND w.group_id=$2 AND child.deleted_at IS NULL
		AND ( ($3 AND (w.state->>'isolated')::boolean)
		   OR ($4 AND (w.state->>'cache_miss_isolated')::boolean) )
		AND child.cache_miss_isolation_child=COALESCE($4 AND (w.state->>'cache_miss_isolated')::boolean,false)
		LIMIT 1),0)`, []any{userID, source.ID, source.SyncIsolationEnabled, source.CacheMissIsolationEnabled}, &id)
	if err != nil || id == 0 {
		return source, err
	}
	return r.GetByIDLite(ctx, id)
}

func ensureIsolationGroup(ctx context.Context, client *dbent.Client, source *dbent.Group, userID int64, cacheMiss bool) (int64, error) {
	sourceID := source.ID
	var targetID int64
	var err error
	child, findErr := client.Group.Query().Where(group.SyncIsolationSourceGroupIDEQ(sourceID), group.CacheMissIsolationChildEQ(cacheMiss)).Only(ctx)
	if findErr != nil && !dbent.IsNotFound(findErr) {
		return 0, findErr
	}
	if child == nil {
		// Different users may cross the threshold together; serialize creation.
		if _, err = client.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, -sourceID); err != nil {
			return 0, err
		}
		child, findErr = client.Group.Query().Where(group.SyncIsolationSourceGroupIDEQ(sourceID), group.CacheMissIsolationChildEQ(cacheMiss)).Only(ctx)
		if findErr != nil && !dbent.IsNotFound(findErr) {
			return 0, findErr
		}
	}
	if child == nil {
		copy := *groupEntityToService(source)
		copy.ID = 0
		copy.DuplicateOperationID = ""
		copy.SyncIsolationSourceGroupID = sourceID
		copy.SyncIsolationEnabled = false
		copy.CacheMissIsolationEnabled = false
		copy.CacheMissIsolationChild = cacheMiss
		copy.IsExclusive = true
		copy.Status = service.StatusActive
		copy.RateSyncGroupIDs = nil
		if err = scanSingleRow(ctx, client, `SELECT isolation_group_name($1,$2)`, []any{source.Name, cacheMiss}, &copy.Name); err != nil {
			return 0, err
		}
		copy.I18n = make(service.GroupI18n, len(source.I18n))
		for locale, text := range source.I18n {
			text.Name = ""
			copy.I18n[locale] = text
		}
		if err = createGroupRecord(ctx, client, &copy); err != nil {
			return 0, err
		}
		targetID = copy.ID
		if _, err = client.ExecContext(ctx, `UPDATE groups SET rate_sync_group_ids=rate_sync_group_ids || jsonb_build_array($2::bigint), updated_at=NOW() WHERE id=$1`, sourceID, targetID); err != nil {
			return 0, err
		}
		if err = enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventGroupChanged, nil, &sourceID, nil); err != nil {
			return 0, err
		}
		if _, err = client.ExecContext(ctx, `SELECT sync_isolation_bindings($1,$2)`, sourceID, targetID); err != nil {
			return 0, err
		}
		if err = enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventGroupChanged, nil, &targetID, nil); err != nil {
			return 0, err
		}
	} else {
		targetID = child.ID
		if child.Status != service.StatusActive {
			if err = client.Group.UpdateOneID(child.ID).SetStatus(service.StatusActive).Exec(ctx); err != nil {
				return 0, err
			}
		}
	}
	if _, err = client.ExecContext(ctx, `INSERT INTO user_allowed_groups (user_id,group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, targetID); err != nil {
		return 0, err
	}
	return targetID, nil
}
