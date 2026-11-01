package store

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/lang"
)

type ModelUsageRow struct {
	ID                               string
	Responses, Input, Cached, Output int64
}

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

func (s *Store) ModelUsage(ctx context.Context) ([]ModelUsageRow, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,responses,input,cached,output FROM model_usage ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("query model usage: %w", err)
	}
	defer rows.Close()
	code := lang.Current()
	result := []ModelUsageRow{}
	for rows.Next() {
		var row ModelUsageRow
		if err := rows.Scan(&row.ID, &row.Responses, &row.Input, &row.Cached, &row.Output); err != nil {
			return nil, fmt.Errorf("read model usage: %w", err)
		}
		if row.ID == "기록 전" {
			row.ID = lang.Text(code, "기록 전")
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
