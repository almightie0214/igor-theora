package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ModelUsageRow counts responses, not runs, including failed model attempts.
type ModelUsageRow struct {
	ID                               string
	Responses, Input, Cached, Output int64
}

// A JSON null Tried is not an item: json_each would otherwise emit one NULL row.
const modelUsageAll = `WITH samples(payload) AS (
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
 ) SELECT id,SUM(responses),SUM(input),SUM(cached),SUM(output) FROM targets GROUP BY id ORDER BY id`

const modelUsageAdd = `CREATE TRIGGER model_usage_add AFTER INSERT ON events
 WHEN NEW.kind IN ('model_response','note') BEGIN
 INSERT INTO model_usage(id,responses,input,cached,output)
 SELECT CASE WHEN COALESCE(json_extract(payload,'$.Model'),'')='' THEN '기록 전'
 ELSE COALESCE(json_extract(payload,'$.Provider'),'') || '/' || json_extract(payload,'$.Model') END,
 CASE WHEN COALESCE(json_extract(payload,'$.Model'),'')='' THEN 0 ELSE 1 END,
 COALESCE(json_extract(payload,'$.Usage.Input'),0),
 COALESCE(json_extract(payload,'$.Usage.CachedInput'),0),
 COALESCE(json_extract(payload,'$.Usage.Output'),0)
 FROM (
 SELECT NEW.payload AS payload WHERE NEW.kind='model_response'
 UNION ALL
 SELECT j.value FROM json_each(CASE WHEN json_type(NEW.payload,'$.Tried')='array' THEN json_extract(NEW.payload,'$.Tried') ELSE '[]' END) j
 WHERE NEW.kind='model_response'
 UNION ALL
 SELECT j.value FROM json_each(CASE WHEN json_type(NEW.payload,'$.provider_tried')='array' THEN json_extract(NEW.payload,'$.provider_tried') ELSE '[]' END) j
 WHERE NEW.kind='note'
 ) WHERE true ON CONFLICT(id) DO UPDATE SET
 responses=responses+excluded.responses, input=input+excluded.input,
 cached=cached+excluded.cached, output=output+excluded.output;
 END`

// The trigger marks a completed fill. Take the write lock before checking it so
// another opener or event writer cannot interleave with the fill.
func ensureModelUsage(db *sql.DB) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("model usage connection: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("lock model usage fill: %w", err)
	}
	defer func() {
		if err != nil {
			_, failure := conn.ExecContext(ctx, "ROLLBACK")
			err = errors.Join(err, failure)
		}
	}()
	var exists bool
	if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='trigger' AND name='model_usage_add')").Scan(&exists); err != nil {
		return fmt.Errorf("inspect model usage trigger: %w", err)
	}
	if !exists {
		for _, query := range []string{"DELETE FROM model_usage", "INSERT INTO model_usage " + modelUsageAll, modelUsageAdd} {
			if _, err := conn.ExecContext(ctx, query); err != nil {
				return fmt.Errorf("fill model usage: %w", err)
			}
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit model usage fill: %w", err)
	}
	return nil
}

// ModelUsage reads totals accumulated by the events INSERT trigger.
func (s *Store) ModelUsage(ctx context.Context) ([]ModelUsageRow, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,responses,input,cached,output FROM model_usage ORDER BY id")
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
