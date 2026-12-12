package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func (s *Store) LoadModels(ctx context.Context, provider string) (map[string]codex.Model, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT model, coalesce(context_window,0), coalesce(provider_window,0),
 configured_window IS NOT NULL, listed=0, coalesce(efforts,'null'), coalesce(service_tiers,'null'), coalesce(CASE WHEN efforts IS NULL THEN results END,'null')
 FROM provider_models LEFT JOIN measured_efforts USING(provider,model) WHERE provider=?`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := map[string]codex.Model{}
	for rows.Next() {
		var name string
		var info codex.Model
		var efforts, tiers, measured []byte
		if err := rows.Scan(&name, &info.Window, &info.ProviderWindow, &info.Configured, &info.ManualOnly, &efforts, &tiers, &measured); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(efforts, &info.Efforts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tiers, &info.ServiceTiers); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(measured, &info.MeasuredEfforts); err != nil {
			return nil, err
		}
		if info.Efforts == nil && info.MeasuredEfforts != nil {
			info.Efforts = []string{}
			for _, m := range info.MeasuredEfforts {
				if m.Supported {
					info.Efforts = append(info.Efforts, m.Effort)
				}
			}
		}
		models[name] = info
	}
	return models, rows.Err()
}

func (s *Store) ModelProviders() ([]string, error) {
	return readRows(s.db, "SELECT DISTINCT provider FROM provider_models ORDER BY provider", func(r *sql.Rows, p *string) error { return r.Scan(p) })
}

func (s *Store) CatalogProviders() ([]string, error) {
	return readRows(s.db, "SELECT provider FROM provider_model_queries ORDER BY provider", func(r *sql.Rows, p *string) error { return r.Scan(p) })
}

// A nil catalog preserves the provider metadata and reconciles only the overrides.
func (s *Store) SaveModels(ctx context.Context, id string, catalog map[string]codex.Model) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if catalog != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO provider_model_queries(provider) VALUES (?) ON CONFLICT(provider) DO NOTHING", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM provider_models WHERE provider=?", id); err != nil {
			return err
		}
		for model, info := range catalog {
			if _, err := tx.ExecContext(ctx, `INSERT INTO provider_models(provider,model,listed,provider_window,efforts,service_tiers)
VALUES (?,?,1,nullif(?,0),nullif(?,'null'),nullif(?,'null'))`, id, model, info.ProviderWindow, jsonText{info.Efforts}, jsonText{info.ServiceTiers}); err != nil {
				return err
			}
		}
	}
	if err := s.applyModelWindows(ctx, tx, []string{id}); err != nil {
		return err
	}
	if catalog != nil {
		// A measurement has no reader once the catalog drops the model or reports its efforts.
		if _, err := tx.ExecContext(ctx, `DELETE FROM measured_efforts WHERE provider=? AND model NOT IN
 (SELECT model FROM provider_models WHERE provider=? AND efforts IS NULL)`, id, id); err != nil {
			return err
		}
	}
	return s.commit(tx)
}

// SaveMeasuredEfforts records measured levels for a model whose catalog reports no efforts.
// A model the table does not hold has no reader, so nothing is saved for it.
func (s *Store) SaveMeasuredEfforts(ctx context.Context, id, model string, measured []codex.MeasuredEffort) error {
	encoded, err := json.Marshal(measured)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO measured_efforts(provider,model,results)
 SELECT provider, model, ? FROM provider_models WHERE provider=? AND model=? AND efforts IS NULL
 ON CONFLICT(provider,model) DO UPDATE SET results=excluded.results`, string(encoded), id, model)
	return err
}

// Role settings are the source of overrides. Read them inside the write transaction
// so a concurrent catalog refresh cannot reapply an earlier file snapshot.
func (s *Store) applyModelWindows(ctx context.Context, tx *sql.Tx, ids []string) error {
	roles, err := config.ReadRoles(s.home)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE provider_models SET configured_window=NULL WHERE provider=? AND configured_window IS NOT NULL", id); err != nil {
			return err
		}
		for _, targets := range roles.All() {
			for _, t := range targets {
				if t.Provider != id || t.ContextWindow <= 0 {
					continue
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO provider_models(provider,model,listed,configured_window) VALUES (?,?,0,?)
ON CONFLICT(provider,model) DO UPDATE SET configured_window=excluded.configured_window`, id, t.Model, t.ContextWindow); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM provider_models WHERE provider=? AND listed=0 AND configured_window IS NULL", id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ApplyModelWindows(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids, err := readRows(tx, "SELECT provider FROM provider_models UNION SELECT provider FROM provider_model_queries", func(r *sql.Rows, id *string) error { return r.Scan(id) })
	if err != nil || len(ids) == 0 {
		return err
	}
	if err := s.applyModelWindows(ctx, tx, ids); err != nil {
		return err
	}
	return tx.Commit()
}
