package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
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
