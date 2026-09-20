package flow

import (
	"context"
	"encoding/json"
)

// PendingIntegrationIntents is a settlement-only owner query for ordinary
// admission. Original intent/request bytes never become a new mutation grant.
func (r Root) PendingIntegrationIntents(ctx context.Context, project ProjectKey) ([]IntegrationIntent, error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.QueryContext(ctx, `SELECT i.evidence FROM flow_integration_intents i
 LEFT JOIN flow_integration_settlements s ON s.intent=i.identity
 WHERE i.project=? AND s.intent IS NULL ORDER BY i.identity`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IntegrationIntent
	for rows.Next() {
		var raw []byte
		var intent IntegrationIntent
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &intent); err != nil {
			return nil, err
		}
		if intent.Request.Project != project || intent.State != "unknown" {
			return nil, ErrInvalidResult
		}
		out = append(out, intent)
	}
	return out, rows.Err()
}
