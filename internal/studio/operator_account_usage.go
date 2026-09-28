package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// OperatorAccountUsage is cached subscription telemetry, not admission authority.
// Grant, principal, credential and raw provider diagnostics never leave this view.
type OperatorAccountUsage struct {
	ObservedAt time.Time
	Windows    []QuotaWindow
}

func storedOperatorUsage(ctx context.Context, tx *sql.Tx, a AccountSnapshot) (*OperatorAccountUsage, error) {
	if !a.Spec.Active || a.Spec.Auth != AuthReady {
		return nil, nil
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='quota'
 AND json_extract(CAST(evidence AS TEXT),'$.Binding.Grant.Account')=? ORDER BY rowid DESC LIMIT 1`, a.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var q QuotaObservation
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, err
	}
	if q.Scope.Principal != a.PrincipalRef || q.ObservedAt.IsZero() || q.ObservedAt.After(time.Now()) || validateObservationBinding(ctx, tx, q.Binding) != nil {
		return nil, nil
	}
	return &OperatorAccountUsage{ObservedAt: q.ObservedAt, Windows: q.Windows}, nil
}
