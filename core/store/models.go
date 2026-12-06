package store

import (
	"context"
	"time"
)

func (s *Store) LoadModels(ctx context.Context, provider string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT model, context_window FROM models WHERE provider = ?", provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	windows := make(map[string]int)
	for rows.Next() {
		var model string
		var size int
		if err := rows.Scan(&model, &size); err != nil {
			return nil, err
		}
		windows[model] = size
	}
	return windows, rows.Err()
}

func (s *Store) SaveModels(ctx context.Context, provider string, windows map[string]int, queried time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := queried.UTC().Format(time.RFC3339Nano)
	for model, size := range windows {
		_, err := tx.ExecContext(ctx, `INSERT INTO models(provider, model, context_window, queried_at) VALUES (?, ?, ?, ?)
   ON CONFLICT(provider, model) DO UPDATE SET context_window=excluded.context_window, queried_at=excluded.queried_at`, provider, model, size, stamp)
		if err != nil {
			return err
		}
	}
	return s.commit(tx)
}
