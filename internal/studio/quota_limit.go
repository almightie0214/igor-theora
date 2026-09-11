package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type quotaLimitObservation struct {
	Group      string
	Dispatch   string
	ObservedAt time.Time
}

// A status is a quota observation, never a no-send or usage receipt. Recording it
// shares the canonical response transaction so other Projects cannot miss it.
func recordQuotaLimit(ctx context.Context, tx *sql.Tx, e DispatchEvidence) error {
	if !quotaDispatch(e) {
		return nil
	}
	observation := quotaLimitObservation{Group: e.Reservation.Binding.Route.Group, Dispatch: e.Dispatch, ObservedAt: time.Now().UTC()}
	raw, err := json.Marshal(observation)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_observations VALUES('quota_limit',?,?)`, e.Dispatch, raw)
	return err
}
func unresolvedQuotaLimit(ctx context.Context, tx *sql.Tx, group string, observations []QuotaObservation, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='quota_limit' AND json_extract(CAST(evidence AS TEXT),'$.Group')=?`, group)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var limit quotaLimitObservation
		if err := json.Unmarshal(raw, &limit); err != nil {
			return err
		}
		if !quotaRecoveryObserved(limit, observations, now) {
			return selectionFailure(ErrAccountUnavailable, "quota_unavailable")
		}
	}
	return rows.Err()
}
func quotaRecoveryObserved(limit quotaLimitObservation, observations []QuotaObservation, now time.Time) bool {
	for _, q := range observations {
		if !q.ObservedAt.After(limit.ObservedAt) || len(q.Windows) == 0 {
			continue
		}
		recovered := true
		for _, w := range q.Windows {
			if w.UsedPercent == nil || *w.UsedPercent < 100 && !freshObservation(q.ObservedAt, now) {
				recovered = false
				continue
			}
			if *w.UsedPercent >= 100 && (w.ResetAt.IsZero() || !w.ResetAt.After(q.ObservedAt) || now.Before(w.ResetAt)) {
				recovered = false
			}
		}
		if recovered {
			return true
		}
	}
	return false
}

func quotaDispatch(e DispatchEvidence) bool {
	if e.OAuth == nil {
		return false
	}
	if e.Status == 429 {
		return true
	}
	h := e.OAuth.HTTPError
	return h != nil && (h.Code == "insufficient_quota" || h.Code == "rate_limit_exceeded")
}
