package store

import "context"

type ItemAnimationSettings struct {
	IntervalSeconds int `json:"interval_seconds"`
}

func (s *Store) ItemAnimationSettings(ctx context.Context) (ItemAnimationSettings, error) {
	var settings ItemAnimationSettings
	err := s.db.QueryRowContext(ctx, `SELECT interval_seconds FROM item_animation_settings WHERE id=TRUE`).Scan(&settings.IntervalSeconds)
	return settings, err
}

func (s *Store) SaveItemAnimationSettings(ctx context.Context, settings ItemAnimationSettings) error {
	if settings.IntervalSeconds < 0 || settings.IntervalSeconds > 86400 {
		return ErrInvalidShopData
	}
	_, err := s.db.ExecContext(ctx, `UPDATE item_animation_settings SET interval_seconds=$1 WHERE id=TRUE`, settings.IntervalSeconds)
	return err
}
