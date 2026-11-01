package store

import (
	"context"
	"database/sql"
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

// Hits read the earlier prompt back; every other stored result is a break that re-sent tokens.
const cacheHitResults = `'hit_5_60','hit_60'`

// The cost rows of a model are its responses and the refresh requests that kept their cache;
// switch attempts without cache data, judge calls and unlabelled rows stay out.
const cacheCostRows = `kind IN ('response','refresh') AND provider IS NOT NULL AND model IS NOT NULL AND input IS NOT NULL`

// A response and its refresh requests share one provider/model row. Since is the earliest cost
// row anywhere, so a window without rows still reports when collection started.
func (s *Store) CacheStats(ctx context.Context, since time.Time) (CacheReport, error) {
	report := CacheReport{Rows: []CacheRow{}}
	var earliest sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(at) FROM usage WHERE `+cacheCostRows).Scan(&earliest); err != nil {
		return report, fmt.Errorf("read cache start: %w", err)
	}
	if earliest.Valid {
		started, err := time.Parse(time.RFC3339, earliest.String)
		if err != nil {
			return report, fmt.Errorf("read cache start: %w", err)
		}
		report.Since = started
	}
	rows, err := s.db.QueryContext(ctx, `SELECT provider,model,COALESCE(cache_result,''),kind,COUNT(*),
 COALESCE(SUM(input),0),COALESCE(SUM(cached_input),0),
 COALESCE(SUM(CASE WHEN cache_write_5m IS NULL OR cache_write_1h IS NULL THEN NULL ELSE cache_write_5m+cache_write_1h END),0),
 COALESCE(SUM(CASE WHEN cache_kept=1 THEN cached_input END),0),
 COALESCE(SUM(CASE WHEN cache_result IS NOT NULL AND cache_result NOT IN (`+cacheHitResults+`) THEN input-cached_input END),0)
 FROM usage WHERE `+cacheCostRows+` AND at>=? GROUP BY provider,model,cache_result,kind`, quotaHistoryBound(since))
	if err != nil {
		return report, fmt.Errorf("query cache records: %w", err)
	}
	defer rows.Close()
	sums := map[string]*CacheRow{}
	for rows.Next() {
		var provider, model, result, kind string
		var count, input, cached, write, kept, reinput int64
		if err := rows.Scan(&provider, &model, &result, &kind, &count, &input, &cached, &write, &kept, &reinput); err != nil {
			return report, fmt.Errorf("read cache record: %w", err)
		}
		key := provider + "/" + model
		sum := sums[key]
		if sum == nil {
			sum = &CacheRow{ID: key, Counts: map[string]int64{}}
			sums[key] = sum
		}
		if result != "" {
			sum.Counts[result] += count
			sum.Counts["reinput"] += reinput
		}
		if kept > 0 {
			sum.Counts["ka_kept_tokens"] += kept
		}
		// A refresh request reads the prompt it keeps alive, so its tokens are the keep-alive side.
		if kind == "refresh" {
			sum.Counts["ka_reads"] += count
			sum.Counts["ka_input"] += input
			sum.Counts["ka_cached"] += cached
			sum.Counts["ka_write"] += write
			continue
		}
		sum.Counts["input"] += input
		sum.Counts["cached"] += cached
		sum.Counts["write"] += write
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
