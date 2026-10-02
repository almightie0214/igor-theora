package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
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
	binding := &ObservationBinding{Grant: GrantBinding{Account: a.ID, AuthGeneration: a.AuthGeneration, PrincipalRef: a.PrincipalRef, CredentialRevision: a.CredentialRevision}, ConfigurationRevision: a.ConfigurationRevision}
	if validateObservationBinding(ctx, tx, binding) != nil {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT q.evidence FROM studio_observations q WHERE q.kind='quota' AND `+accountQuotaPredicate+` ORDER BY q.revision`, accountQuotaArgs(a)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var observations []QuotaObservation
	now := time.Now()
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var q QuotaObservation
		if err = json.Unmarshal(raw, &q); err != nil {
			return nil, err
		}
		if q.Scope.Principal == a.PrincipalRef && !q.ObservedAt.IsZero() && !q.ObservedAt.After(now) {
			observations = append(observations, q)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return mergeOperatorQuotaWindows(observations), nil
}

// Immutable deltas replace a complete window, never an unreported sibling.
// Arrival/replay order is not observation order; ties use stable revision order.
func mergeOperatorQuotaWindows(observations []QuotaObservation) *OperatorAccountUsage {
	if len(observations) == 0 {
		return nil
	}
	sort.SliceStable(observations, func(i, j int) bool { return observations[i].ObservedAt.After(observations[j].ObservedAt) })
	out := &OperatorAccountUsage{ObservedAt: observations[0].ObservedAt}
	seen := map[string]bool{}
	for _, q := range observations {
		for _, w := range q.Windows {
			if !seen[w.Name] {
				out.Windows = append(out.Windows, w)
				seen[w.Name] = true
			}
		}
	}
	sort.Slice(out.Windows, func(i, j int) bool { return out.Windows[i].Name < out.Windows[j].Name })
	return out
}
