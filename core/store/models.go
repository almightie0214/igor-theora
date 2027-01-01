package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
)

func (s *Store) LoadModels(ctx context.Context, p codex.Provider) (map[string]codex.Model, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.model, coalesce(context_window,0), coalesce(provider_window,0),
 configured_window IS NOT NULL, listed=0, coalesce(efforts,'null'), coalesce(service_tiers,'null'), coalesce(CASE WHEN efforts IS NULL THEN results END,'null'),
 coalesce(line,''), coalesce(released,0), coalesce(rank,0), coalesce(hidden,0)
 FROM provider_models m LEFT JOIN measured_efforts e USING(provider,model) LEFT JOIN model_lines l USING(provider,model) WHERE m.provider=?`, p.CatalogKey())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := map[string]codex.Model{}
	for rows.Next() {
		var name string
		var info codex.Model
		var efforts, tiers, measured []byte
		if err := rows.Scan(&name, &info.Window, &info.ProviderWindow, &info.Configured, &info.ManualOnly, &efforts, &tiers, &measured,
			&info.Line, &info.Released, &info.Rank, &info.Hidden); err != nil {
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

func (s *Store) ModelProviders(registry provider.Registry) ([]codex.Provider, error) {
	providers, err := modelProviders(s.db, registry, nil)
	slices.SortFunc(providers, func(a, b codex.Provider) int { return strings.Compare(a.ID, b.ID) })
	return providers, err
}

func modelProviders(db queryer, registry provider.Registry, signedIn []string) ([]codex.Provider, error) {
	keys, err := readRows(db, "SELECT DISTINCT provider FROM provider_models ORDER BY provider", func(r *sql.Rows, key *string) error { return r.Scan(key) })
	if err != nil {
		return nil, err
	}
	var providers []codex.Provider
	for _, p := range registry {
		if _, listed := slices.BinarySearch(keys, p.CatalogKey()); listed || slices.Contains(signedIn, p.ID) {
			providers = append(providers, p)
		}
	}
	return providers, nil
}

// A nil catalog preserves the provider metadata and reconciles only the overrides.
func (s *Store) SaveModels(ctx context.Context, p codex.Provider, catalog map[string]codex.Model) error {
	key := p.CatalogKey()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if catalog != nil {
		for _, table := range []string{"provider_models", "model_lines"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE provider=?", key); err != nil {
				return err
			}
		}
		for model, info := range catalog {
			if _, err := tx.ExecContext(ctx, "INSERT INTO model_lines VALUES (?,?,?,?,?,?)", key, model, info.Line, info.Released, info.Rank, info.Hidden); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO provider_models(provider,model,listed,provider_window,efforts,service_tiers)
VALUES (?,?,1,nullif(?,0),nullif(?,'null'),nullif(?,'null'))`, key, model, info.ProviderWindow, jsonText{info.Efforts}, jsonText{info.ServiceTiers}); err != nil {
				return err
			}
		}
	}
	if err := s.applyModelWindows(ctx, tx, []codex.Provider{p}); err != nil {
		return err
	}
	if catalog != nil {
		// A measurement has no reader once the catalog drops the model or reports its efforts.
		if _, err := tx.ExecContext(ctx, `DELETE FROM measured_efforts WHERE provider=? AND model NOT IN
 (SELECT model FROM provider_models WHERE provider=? AND efforts IS NULL)`, key, key); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.written(nil)
}

// SaveMeasuredEfforts records measured levels for a model whose catalog reports no efforts.
// A model the table does not hold has no reader, so nothing is saved for it.
func (s *Store) SaveMeasuredEfforts(ctx context.Context, p codex.Provider, model string, measured []codex.MeasuredEffort) error {
	encoded, err := json.Marshal(measured)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO measured_efforts(provider,model,results)
 SELECT provider, model, ? FROM provider_models WHERE provider=? AND model=? AND efforts IS NULL
 ON CONFLICT(provider,model) DO UPDATE SET results=excluded.results`, string(encoded), p.CatalogKey(), model)
	return err
}

// Role settings are the source of overrides. Read them inside the write transaction
// so a concurrent catalog refresh cannot reapply an earlier file snapshot.
func (s *Store) applyModelWindows(ctx context.Context, tx *sql.Tx, providers []codex.Provider) error {
	roles, err := config.ReadRoles(s.home)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, p := range providers {
		key := p.CatalogKey()
		if _, err := tx.ExecContext(ctx, "UPDATE provider_models SET configured_window=NULL WHERE provider=? AND configured_window IS NOT NULL", key); err != nil {
			return err
		}
		for _, targets := range roles.All() {
			for _, t := range targets {
				if t.Provider != p.ID || t.ContextWindow <= 0 {
					continue
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO provider_models(provider,model,listed,configured_window) VALUES (?,?,0,?)
ON CONFLICT(provider,model) DO UPDATE SET configured_window=excluded.configured_window`, key, t.Model, t.ContextWindow); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM provider_models WHERE provider=? AND listed=0 AND configured_window IS NULL", key); err != nil {
			return err
		}
	}
	return nil
}

// ApplyModelWindows applies the overrides to every listed provider and to the
// signed-in ones, whose list may be empty.
func (s *Store) ApplyModelWindows(ctx context.Context, registry provider.Registry, signedIn []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Reconcile definitions here for both console saves and direct edits to the settings file.
	active := []string{}
	for _, p := range registry {
		if p.Format != "" {
			active = append(active, p.CatalogKey())
		}
	}
	for _, table := range []string{"provider_models", "measured_efforts", "model_lines"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE provider GLOB 'custom:*'
 AND provider NOT IN (SELECT value FROM json_each(?))`, jsonText{active}); err != nil {
			return err
		}
	}
	providers, err := modelProviders(tx, registry, signedIn)
	if err != nil {
		return err
	}
	if len(providers) > 0 {
		if err := s.applyModelWindows(ctx, tx, providers); err != nil {
			return err
		}
	}
	return tx.Commit()
}
