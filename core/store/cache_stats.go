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

// ID matches the stored cache key: follows plus each break reason or hit interval.
type CacheRow struct {
	ID     string
	Counts map[string]int64
}

// Since is the earliest cache record, not the start of the requested period.
type CacheReport struct {
	Rows  []CacheRow
	Since time.Time
}

// Sums runs.cache; the events INSERT trigger already accumulated each response.
func (s *Store) CacheStats(ctx context.Context, since time.Time) (CacheReport, error) {
	report := CacheReport{Rows: []CacheRow{}}
	rows, err := s.db.QueryContext(ctx, "SELECT started_at, cache FROM runs WHERE cache IS NOT NULL ORDER BY id")
	if err != nil {
		return report, fmt.Errorf("query cache records: %w", err)
	}
	defer rows.Close()
	sums := make(map[string]*CacheRow)
	for rows.Next() {
		var at, body string
		if err := rows.Scan(&at, &body); err != nil {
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
		var keys map[string]map[string]int64
		if err := json.Unmarshal([]byte(body), &keys); err != nil {
			return report, fmt.Errorf("parse cache record: %w", err)
		}
		for key, counts := range keys {
			sum := sums[key]
			if sum == nil {
				sum = &CacheRow{ID: key, Counts: make(map[string]int64)}
				sums[key] = sum
			}
			for result, count := range counts {
				sum.Counts[result] += count
			}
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
func ensureCacheTrigger(db *sql.DB) error {
	if _, err := db.Exec(runsCacheAdd); err != nil {
		return fmt.Errorf("create cache trigger: %w", err)
	}
	return nil
}

const cacheKeyPath = `'$."'||COALESCE(json_extract(NEW.payload,'$.Provider'),'')` +
	`||CASE WHEN COALESCE(json_extract(NEW.payload,'$.Cache.TTL'),'')='' THEN ''` +
	` ELSE '/'||json_extract(NEW.payload,'$.Cache.TTL') END||'"'`

const cacheReasonPath = cacheKeyPath + `||'.'||json_extract(NEW.payload,'$.Cache.Result')`

const cacheFollowsPath = cacheKeyPath + `||'.follows'`

// An empty reason must not address an empty object member, so that case is a separate statement.
const runsCacheAdd = `CREATE TRIGGER IF NOT EXISTS runs_cache_add AFTER INSERT ON events
WHEN NEW.kind='model_response' AND json_type(NEW.payload,'$.Cache')='object' BEGIN
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),
  ` + cacheReasonPath + `,COALESCE(json_extract(cache,` + cacheReasonPath + `),0)+1,
  ` + cacheFollowsPath + `,COALESCE(json_extract(cache,` + cacheFollowsPath + `),0)+1)
 WHERE id=NEW.run_id AND COALESCE(json_extract(NEW.payload,'$.Cache.Result'),'')<>'';
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),
  ` + cacheFollowsPath + `,COALESCE(json_extract(cache,` + cacheFollowsPath + `),0)+1)
 WHERE id=NEW.run_id AND COALESCE(json_extract(NEW.payload,'$.Cache.Result'),'')='';
END`
