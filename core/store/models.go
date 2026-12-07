package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (s *Store) LoadModels(ctx context.Context, provider string) (map[string]codex.Model, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT model, context_window, configured, coalesce(efforts,'null'), coalesce(service_tiers,'null')
 FROM models WHERE provider = ?`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := make(map[string]codex.Model)
	for rows.Next() {
		var model string
		var info codex.Model
		var efforts, tiers []byte
		if err := rows.Scan(&model, &info.Window, &info.Configured, &efforts, &tiers); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(efforts, &info.Efforts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tiers, &info.ServiceTiers); err != nil {
			return nil, err
		}
		models[model] = info
	}
	return models, rows.Err()
}

func (s *Store) SaveModels(ctx context.Context, provider string, models map[string]codex.Model, queried time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := queried.UTC().Format(time.RFC3339Nano)
	for model, info := range models {
		_, err := tx.ExecContext(ctx, `INSERT INTO models(provider, model, context_window, configured, efforts, service_tiers, queried_at)
 VALUES (?, ?, ?, ?, nullif(?, 'null'), nullif(?, 'null'), ?)
 ON CONFLICT(provider, model) DO UPDATE SET context_window=excluded.context_window, configured=excluded.configured, efforts=excluded.efforts,
 service_tiers=excluded.service_tiers, queried_at=excluded.queried_at`, provider, model, info.Window, info.Configured, jsonText{info.Efforts}, jsonText{info.ServiceTiers}, stamp)
		if err != nil {
			return err
		}
	}
	return s.commit(tx)
}

func (s *Store) Models() ([]json.RawMessage, error) {
	return jsonRows(s.db, `SELECT json_object('provider',provider,'model',model,'context_window',context_window,'configured',json(iif(configured,'true','false')),
 'efforts',json(efforts),'service_tiers',json(service_tiers),'queried_at',queried_at)
 FROM models ORDER BY provider,model`)
}
