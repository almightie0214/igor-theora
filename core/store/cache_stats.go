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

// CacheRow is one row key's summed counts, keyed exactly as the run rows store
// them: follows plus each break reason or hit interval.
type CacheRow struct {
	ID     string
	Counts map[string]int64
}

// CacheReport lists row keys in id order and the earliest run start that
// carries a cache record. That start is not limited to the requested period.
type CacheReport struct {
	Rows  []CacheRow
	Since time.Time
}

// CacheStats sums runs.cache over runs started at or after since. It reads no
// events; the events INSERT trigger accumulates each response in its run.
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

// addRunCacheColumn adds runs.cache to databases created before cache records.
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

// ensureCacheTrigger accumulates each judged response in its run. Old events
// are not read again, so the trigger is also the marker of a completed open.
func ensureCacheTrigger(db *sql.DB) error {
	if _, err := db.Exec(runsCacheAdd); err != nil {
		return fmt.Errorf("create cache trigger: %w", err)
	}
	return nil
}

// The row key is the provider, plus the cache time when the response had one.
const cacheKeyPath = `'$."'||COALESCE(json_extract(NEW.payload,'$.Provider'),'')` +
	`||CASE WHEN COALESCE(json_extract(NEW.payload,'$.Cache.TTL'),'')='' THEN ''` +
	` ELSE '/'||json_extract(NEW.payload,'$.Cache.TTL') END||'"'`

const cacheReasonPath = cacheKeyPath + `||'.'||json_extract(NEW.payload,'$.Cache.Result')`

const cacheFollowsPath = cacheKeyPath + `||'.follows'`

// A response with no reason counts only as a followed response, so the two
// statements keep that case from addressing an empty object member.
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
