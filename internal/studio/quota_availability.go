package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Quota scope is global and survives account configuration or credential changes.
func (s *Store) quotaAvailable(ctx context.Context, a AccountSnapshot, now time.Time) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		observations, err := groupQuotaObservations(ctx, tx, a.Spec.QuotaGroup)
		if err != nil {
			return err
		}
		if !quotaWindowsAvailable(observations, now) {
			return selectionFailure(ErrAccountUnavailable, "quota_unavailable")
		}
		return unresolvedQuotaLimit(ctx, tx, a.Spec.QuotaGroup, observations, now)
	})
}
func groupQuotaObservations(ctx context.Context, tx *sql.Tx, group string) ([]QuotaObservation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.evidence FROM studio_observations o WHERE o.kind='quota' AND json_extract(CAST(o.evidence AS TEXT),'$.Binding.Grant.Account') IN (SELECT DISTINCT id FROM studio_accounts WHERE json_extract(CAST(snapshot AS TEXT),'$.Spec.QuotaGroup')=?) ORDER BY o.rowid`, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var observations []QuotaObservation
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var q QuotaObservation
		if err := json.Unmarshal(raw, &q); err != nil {
			return nil, err
		}
		observations = append(observations, q)
	}
	return observations, rows.Err()
}
func quotaWindowsAvailable(observations []QuotaObservation, now time.Time) bool {
	limits := map[string]QuotaWindow{}
	seen := map[string]time.Time{}
	for _, q := range observations {
		for _, w := range q.Windows {
			if !q.ObservedAt.After(seen[w.Name]) || w.UsedPercent == nil {
				continue
			}
			seen[w.Name] = q.ObservedAt
			if !w.ResetAt.After(q.ObservedAt) {
				w.ResetAt = time.Time{}
			}
			if *w.UsedPercent >= 100 {
				limits[w.Name] = w
			} else if freshObservation(q.ObservedAt, now) {
				delete(limits, w.Name)
			}
		}
	}
	for _, w := range limits {
		if w.ResetAt.IsZero() || now.Before(w.ResetAt) {
			return false
		}
	}
	return true
}
