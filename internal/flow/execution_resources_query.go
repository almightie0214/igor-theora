package flow

import (
	"context"
	"database/sql"
)

// CallResourceObservation separates this Project's holds from shared usage.
// Quarantined/unknown holds are counted, never reclaimed by observation.
type CallResourceObservation struct {
	Kind        string
	Key         string
	Capacity    int
	Held        int
	ProjectHeld int
	Quarantined int
}

// QueryCallResources observes shared holds without requiring a published Goal.
// Counts are local Flow reservations, never provider quota or release authority.
func (r Root) QueryCallResources(ctx context.Context, project ProjectKey) (out []CallResourceObservation, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	if blank(project) {
		return nil, ErrNotFound
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = executionCallResources(ctx, tx, project)
		return e
	})
	return
}

func executionCallResources(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]CallResourceObservation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.kind,r.resource_key,r.capacity,COUNT(h.reservation_id),
 COALESCE(SUM(CASE WHEN c.project=? THEN 1 ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN s.state='quarantined' THEN 1 ELSE 0 END),0)
 FROM flow_call_resources r LEFT JOIN flow_call_holds h ON h.kind=r.kind AND h.resource_key=r.resource_key
 LEFT JOIN flow_call_reservations c ON c.id=h.reservation_id LEFT JOIN flow_call_states s ON s.reservation_id=c.id
 GROUP BY r.kind,r.resource_key,r.capacity ORDER BY r.kind,r.resource_key`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CallResourceObservation{}
	for rows.Next() {
		var item CallResourceObservation
		if err := rows.Scan(&item.Kind, &item.Key, &item.Capacity, &item.Held, &item.ProjectHeld, &item.Quarantined); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
