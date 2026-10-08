package store

import (
	"context"
	"fmt"
)

// ModelUsageRow counts responses, not runs, including failed model attempts.
type ModelUsageRow struct {
	ID                               string
	Responses, Input, Cached, Output int64
}

// ModelUsage reads event usage. Run totals cannot identify a model switch.
// A JSON null Tried is not an item: json_each would otherwise emit one NULL row.
func (s *Store) ModelUsage(ctx context.Context) ([]ModelUsageRow, error) {
	rows, err := s.db.QueryContext(ctx, `WITH samples(payload) AS (
 SELECT payload FROM events WHERE kind='model_response'
 UNION ALL
 SELECT j.value FROM events e, json_each(CASE WHEN json_type(e.payload,'$.Tried')='array' THEN json_extract(e.payload,'$.Tried') ELSE '[]' END) j
 WHERE e.kind='model_response'
 UNION ALL
 SELECT j.value FROM events e, json_each(CASE WHEN json_type(e.payload,'$.provider_tried')='array' THEN json_extract(e.payload,'$.provider_tried') ELSE '[]' END) j
 WHERE e.kind='note'
 ), targets AS (
 SELECT CASE WHEN COALESCE(json_extract(payload,'$.Model'),'')='' THEN '기록 전'
 ELSE COALESCE(json_extract(payload,'$.Provider'),'') || '/' || json_extract(payload,'$.Model') END AS id,
 CASE WHEN COALESCE(json_extract(payload,'$.Model'),'')='' THEN 0 ELSE 1 END AS responses,
 COALESCE(json_extract(payload,'$.Usage.Input'),0) AS input,
 COALESCE(json_extract(payload,'$.Usage.CachedInput'),0) AS cached,
 COALESCE(json_extract(payload,'$.Usage.Output'),0) AS output FROM samples
 ) SELECT id,SUM(responses),SUM(input),SUM(cached),SUM(output) FROM targets GROUP BY id ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query model usage: %w", err)
	}
	defer rows.Close()
	result := []ModelUsageRow{}
	for rows.Next() {
		var row ModelUsageRow
		if err := rows.Scan(&row.ID, &row.Responses, &row.Input, &row.Cached, &row.Output); err != nil {
			return nil, fmt.Errorf("read model usage: %w", err)
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
