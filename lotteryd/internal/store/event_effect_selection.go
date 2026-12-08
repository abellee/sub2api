package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strconv"

	"lotteryd/api/events"
	"lotteryd/internal/effects"
)

type EventEffectItem struct {
	ItemID int64       `json:"item_id"`
	Effect EventAction `json:"effect"`
}

func validEventEffectKind(kind string) bool {
	return kind == "usage_credit" || kind == "grant_points" || kind == "grant_item" || kind == "grant_balance"
}

func eventRecipient(e events.Event, r EventRule) int64 {
	if r.Recipient == "user" {
		return e.UserID
	}
	field := map[string]string{"inviter": "inviter_id", "invitee": "invitee_id", "actor": "actor_id"}[r.Recipient]
	uid, _ := strconv.ParseInt(e.Data[field], 10, 64)
	return uid
}

func snapshotEventItemEffects(ctx context.Context, tx *sql.Tx, e events.Event, r *EventRule) error {
	if r.Action.Kind != "item_effect" {
		return nil
	}
	if r.Action.EffectKind == "" {
		var kind, params string
		err := tx.QueryRowContext(ctx, `SELECT kind,params_json FROM items WHERE id=$1`, r.Action.ItemID).Scan(&kind, &params)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var action EventAction
		if err == nil && json.Unmarshal([]byte(params), &action) == nil {
			action.Kind = kind
		} else {
			action = EventAction{}
		}
		r.ResolvedAction = &action
		return nil
	}
	// Freeze owned item effects with the event, just like explicitly selected items.
	rows, err := tx.QueryContext(ctx, `SELECT i.id,i.params_json FROM items i JOIN user_items u ON u.item_id=i.id WHERE u.user_id=$1 AND u.quantity>0 AND i.status='active' AND i.kind=$2 ORDER BY i.id`, eventRecipient(e, *r), r.Action.EffectKind)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item EventEffectItem
		var params string
		if err := rows.Scan(&item.ItemID, &params); err != nil {
			return err
		}
		if json.Unmarshal([]byte(params), &item.Effect) != nil {
			continue
		}
		item.Effect.Kind = r.Action.EffectKind
		r.EffectItems = append(r.EffectItems, item)
	}
	return rows.Err()
}

func (s *Store) selectEventEffectItem(ctx context.Context, tx *sql.Tx, e events.Event, r *EventRule) error {
	if r.Action.EffectKind == "" {
		return nil
	}
	uid := eventRecipient(e, *r)
	candidates := make([]EventRule, 0, len(r.EffectItems))
	stocks := map[int64]itemStock{}
	for _, item := range r.EffectItems {
		var raw []byte
		var mode string
		var requiresEvent bool
		err := tx.QueryRowContext(ctx, `SELECT usage_scope,use_mode,requires_event FROM items WHERE id=$1 AND status='active'`, item.ItemID).Scan(&raw, &mode, &requiresEvent)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if mode == "active" && !requiresEvent {
			continue
		}
		var scope effects.ItemUsageScope
		if err := json.Unmarshal(raw, &scope); err != nil {
			return err
		}
		if !scope.MatchesAt(e.Data, e.OccurredAt) {
			continue
		}
		stock, err := firstItemStock(ctx, tx, uid, item.ItemID, true, e.OccurredAt)
		if errors.Is(err, ErrInsufficientItem) {
			continue
		}
		if err != nil {
			return err
		}
		candidate := *r
		candidate.Action.ItemID = item.ItemID
		candidate.ResolvedAction = &item.Effect
		candidate.EffectItems = nil
		candidates = append(candidates, candidate)
		stocks[item.ItemID] = stock
	}
	if len(candidates) == 0 {
		return nil
	}
	if isCreditRule(*r) {
		if err := s.rankCreditRules(ctx, tx, e, candidates); err != nil {
			return err
		}
	} else {
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := stocks[candidates[i].Action.ItemID].ExpiresAt, stocks[candidates[j].Action.ItemID].ExpiresAt
			if a.Valid != b.Valid {
				return a.Valid
			}
			return a.Valid && a.Time.Before(b.Time)
		})
	}
	*r = candidates[0]
	return nil
}
