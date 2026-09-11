package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
)

// SelectionObservation excludes claim tokens, credentials, private input and
// continuation. Reservation association is not proof of current Flow holds.
type SelectionObservation struct {
	Sequence                                        int64
	ID, Project, Run, NodeRun, Invocation, Dispatch string
	Policy                                          RotationSnapshot
	Route                                           SelectionRoute
	Reason, ReservationID, ReservationReason        string
	FixedAccount                                    AccountID
	ApprovedPool                                    []AccountID
	AdmittedPolicyRevision                          string
	Effect                                          string
	Usage                                           *InvocationUsage
}

type RotationObservations struct {
	Entries []SelectionObservation
	Next    int64
	More    bool
}

// QueryRotationObservations pages global selection history for trusted admins.
// It reads existing owner evidence only; no selection, reservation or HTTP work.
func (s *Store) QueryRotationObservations(ctx context.Context, caller PolicyCaller, after int64, limit int) (out RotationObservations, err error) {
	if err = caller.validate(); err != nil {
		return
	}
	if after < 0 || limit < 1 || limit > MaxQueryEntries {
		return out, ErrConflict
	}
	out.Entries, out.Next = []SelectionObservation{}, after
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT s.rowid,s.receipt,r.admission,b.receipt,COALESCE(h.evidence,i.evidence)
 FROM studio_selections s JOIN studio_runs r ON r.run_id=s.run_id
 LEFT JOIN studio_selection_reservations b ON b.selection=s.id
 LEFT JOIN studio_http_intents i ON i.selection=s.id
 LEFT JOIN studio_http_responses h ON h.dispatch=i.dispatch
 WHERE s.rowid>? ORDER BY s.rowid LIMIT ?`, after, limit+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Entries) == limit {
				out.More = true
				break
			}
			var seq int64
			var selected, admission, reservation, dispatch []byte
			if e = rows.Scan(&seq, &selected, &admission, &reservation, &dispatch); e != nil {
				return e
			}
			item, e := selectionObservation(selected, admission, reservation, dispatch)
			if e != nil {
				return e
			}
			item.Sequence = seq
			out.Entries = append(out.Entries, item)
			out.Next = seq
		}
		return rows.Err()
	})
	return
}

func selectionObservation(selected, admission, reservation, dispatch []byte) (out SelectionObservation, err error) {
	var s SelectionReceipt
	var a AdmissionSnapshot
	if err = json.Unmarshal(selected, &s); err != nil {
		return
	}
	if err = json.Unmarshal(admission, &a); err != nil {
		return
	}
	var material struct{ Route admittedRoute }
	if err = json.Unmarshal(a.Crew, &material); err != nil {
		return
	}
	b, route := s.Binding, material.Route
	out = SelectionObservation{ID: s.ID, Project: b.Project, Run: b.AgentRun, NodeRun: b.RunID, Invocation: b.Invocation, Dispatch: b.Dispatch, Policy: s.Policy, Route: b.Route, Reason: s.Reason, FixedAccount: route.FixedAccount, ApprovedPool: route.ApprovedPool, AdmittedPolicyRevision: strconv.FormatUint(a.SelectionPolicy.Revision, 10), Effect: "no_dispatch_evidence"}
	if len(reservation) > 0 {
		var r ReservationResult
		if err = json.Unmarshal(reservation, &r); err != nil {
			return
		}
		out.ReservationID, out.ReservationReason = r.ReservationID, r.Reason
	}
	if len(dispatch) > 0 {
		var d DispatchEvidence
		if err = json.Unmarshal(dispatch, &d); err != nil {
			return
		}
		out.Effect = "unknown"
		if d.OAuth != nil {
			if d.OAuth.NoDispatch {
				out.Effect = "not_dispatched"
			} else if d.OAuth.Result.Terminal.Effect == "ended" {
				out.Effect = "ended"
			}
			if d.OAuth.Result.Invocation != "" {
				out.Usage = &d.OAuth.Result.Usage
			}
		}
	}
	return
}
