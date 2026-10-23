package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type CacheRow struct {
	ID     string
	Counts map[string]int64
}

type CacheReport struct {
	Rows  []CacheRow
	Since time.Time
}

func (s *Store) CacheStats(ctx context.Context, since time.Time) (CacheReport, error) {
	report := CacheReport{Rows: []CacheRow{}}
	rows, err := s.db.QueryContext(ctx, `SELECT started_at, j.key, j.value FROM runs, json_each(runs.cache) j
 WHERE json_type(j.value,'$.input') IS NOT NULL ORDER BY runs.id`)
	if err != nil {
		return report, fmt.Errorf("query cache records: %w", err)
	}
	defer rows.Close()
	sums := make(map[string]*CacheRow)
	for rows.Next() {
		var at, key, body string
		if err := rows.Scan(&at, &key, &body); err != nil {
			return report, fmt.Errorf("read cache record: %w", err)
		}
		started, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return report, fmt.Errorf("read cache start: %w", err)
		}
		if report.Since.IsZero() || started.Before(report.Since) {
			report.Since = started
		}
		if started.Before(since) {
			continue
		}
		var counts map[string]int64
		if err := json.Unmarshal([]byte(body), &counts); err != nil {
			return report, fmt.Errorf("parse cache record: %w", err)
		}
		sum := sums[key]
		if sum == nil {
			sum = &CacheRow{ID: key, Counts: make(map[string]int64)}
			sums[key] = sum
		}
		for result, count := range counts {
			sum.Counts[result] += count
		}
	}
	if err := rows.Err(); err != nil {
		return report, fmt.Errorf("read cache rows: %w", err)
	}
	for _, sum := range sums {
		report.Rows = append(report.Rows, *sum)
	}
	sort.Slice(report.Rows, func(i, j int) bool { return report.Rows[i].ID < report.Rows[j].ID })
	return report, nil
}

func addRunCacheColumn(db *sql.DB) error {
	found, err := columnExists(db, "runs", "cache")
	if err != nil || found {
		return err
	}
	if _, err := db.Exec("ALTER TABLE runs ADD COLUMN cache TEXT"); err != nil {
		// Another opener may have added the column after our inspection.
		if !strings.Contains(err.Error(), "duplicate column name: cache") {
			return fmt.Errorf("add runs.cache: %w", err)
		}
	}
	return nil
}

// Only new events are accumulated; opening a store does not backfill old events.
func ensureCacheTrigger(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin cache trigger: %w", err)
	}
	defer rollback(tx, &err)
	// Lock before inspection so event writers cannot run between drop and create.
	if _, err := tx.Exec("UPDATE runs SET id=id WHERE 0"); err != nil {
		return fmt.Errorf("lock cache trigger: %w", err)
	}
	var body string
	if err := tx.QueryRow("SELECT COALESCE((SELECT sql FROM sqlite_master WHERE type='trigger' AND name='runs_cache_add'),'')").Scan(&body); err != nil {
		return fmt.Errorf("inspect cache trigger: %w", err)
	}
	if body != runsCacheAdd {
		for _, query := range []string{"DROP TRIGGER IF EXISTS runs_cache_add", runsCacheAdd} {
			if _, err := tx.Exec(query); err != nil {
				return fmt.Errorf("replace cache trigger: %w", err)
			}
		}
	}
	return tx.Commit()
}

const cacheKeyPath = `'$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),''))`

const cacheReasonPath = cacheKeyPath + `||'.'||json_extract(NEW.payload,'$.Cache.Result')`

const cacheFollowsPath = cacheKeyPath + `||'.follows'`

const runsCacheAdd = `CREATE TRIGGER runs_cache_add AFTER INSERT ON events
WHEN NEW.kind='model_response' AND json_type(NEW.payload,'$.Cache')='object' BEGIN
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),` + cacheKeyPath + `,json((
  SELECT json_group_object(key,total) FROM (
   SELECT key,SUM(value) AS total FROM (
    SELECT key,value FROM json_each(COALESCE(json_extract(cache,` + cacheKeyPath + `),'{}'))
    UNION ALL SELECT key,value FROM json_each(NEW.payload,'$.Cache.Add')
   ) GROUP BY key
  )
 ))) WHERE id=NEW.run_id AND json_type(NEW.payload,'$.Cache.Add')='object';
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),
  ` + cacheReasonPath + `,COALESCE(json_extract(cache,` + cacheReasonPath + `),0)+1)
 WHERE id=NEW.run_id AND COALESCE(json_extract(NEW.payload,'$.Cache.Result'),'')<>'';
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),
  ` + cacheFollowsPath + `,COALESCE(json_extract(cache,` + cacheFollowsPath + `),0)+1)
 WHERE id=NEW.run_id AND json_type(NEW.payload,'$.Cache.Result')='text';
END`
