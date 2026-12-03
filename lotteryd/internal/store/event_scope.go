package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"lotteryd/api/events"
)

func (s *Store) GetEventScope(ctx context.Context) (events.Scope, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM sync_state WHERE key='gameplay_event_scope'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return events.AllUsersScope(), nil
	}
	if err != nil {
		return events.Scope{}, err
	}
	var scope events.Scope
	if err = json.Unmarshal([]byte(raw), &scope); err != nil {
		return scope, err
	}
	return scope, scope.Validate()
}

func (s *Store) SetEventScope(ctx context.Context, scope events.Scope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Mode == "all" || scope.UserIDs == nil {
		scope.UserIDs = []int64{}
	}
	raw, err := json.Marshal(scope)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO sync_state(key,value) VALUES('gameplay_event_scope',$1) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(raw))
	return err
}
