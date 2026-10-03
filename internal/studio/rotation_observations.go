package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// SelectionObservation excludes claim tokens, credentials, private input and
// continuation. Operation evidence is not dispatch authority.
type SelectionObservation struct {
	SourceKind                                            string
	AuthoringCase                                         string `json:",omitempty"`
	AuthoringRevision                                     uint64 `json:",omitzero"`
	Sequence                                              int64
	ID, Project, Run, WorkExecution, Invocation, Dispatch string
	Policy                                                RotationSnapshot
	Route                                                 SelectionRoute
	Reason, OperationID                                   string
	Effect                                                string
	Usage                                                 *InvocationUsage
}

type RotationObservations struct {
	Entries []SelectionObservation
	Next    int64
	More    bool
}

// QueryRotationObservations pages global selection history for trusted admins.
// It reads existing owner evidence only; no selection or HTTP work.
func (s *Store) QueryRotationObservations(ctx context.Context, caller PolicyCaller, after int64, limit int) (out RotationObservations, err error) {
	if err = caller.validate(); err != nil {
		return
	}
	if after < 0 || limit < 1 || limit > MaxQueryEntries {
		return out, ErrConflict
	}
	out.Entries, out.Next = []SelectionObservation{}, after
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT s.rowid,s.owner,s.receipt,COALESCE(r.admission,X''),b.receipt,COALESCE(h.evidence,i.evidence)
 FROM studio_selections s LEFT JOIN studio_runs r ON r.run_id=json_extract(s.owner,'$.Studio.AgentRun')
 LEFT JOIN studio_call_operations b ON b.selection=s.id
 LEFT JOIN studio_http_intents i ON i.selection=s.id
 LEFT JOIN studio_http_responses h ON h.dispatch=i.dispatch AND h.kind='response'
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
			var source, selected, admission, reservation, dispatch []byte
			if e = rows.Scan(&seq, &source, &selected, &admission, &reservation, &dispatch); e != nil {
				return e
			}
			item, e := selectionObservation(selected, admission, reservation, dispatch)
			if e != nil {
				return e
			}
			if e := applySelectionOwner(source, &item); e != nil {
				return e
			}
			if e := applyCallConfirmations(ctx, tx, &item); e != nil {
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
	if len(admission) != 0 {
		err = json.Unmarshal(admission, &a)
	}
	if err != nil {
		return
	}
	b := s.Binding
	out = SelectionObservation{ID: s.ID, Project: b.Project, Run: b.AgentRun, WorkExecution: b.RunID, Invocation: b.Invocation, Dispatch: b.Dispatch, Policy: s.Policy, Route: b.Route, Reason: s.Reason, Effect: "no_dispatch_evidence"}
	if len(reservation) > 0 {
		var r CallOperation
		if err = json.Unmarshal(reservation, &r); err != nil {
			return
		}
		out.OperationID = r.OperationID
	}
	if len(dispatch) > 0 {
		var d DispatchEvidence
		if err = json.Unmarshal(dispatch, &d); err != nil {
			return
		}
		out.Effect = "unknown"
		if d.Invocation != nil {
			if d.Invocation.NoDispatch {
				out.Effect = "not_dispatched"
			} else if d.Invocation.Result.Terminal.Effect == "ended" {
				out.Effect = "ended"
			}
			if d.Invocation.Result.Invocation != "" {
				out.Usage = &d.Invocation.Result.Usage
			}
		}
	}
	return
}

func applySelectionOwner(raw []byte, item *SelectionObservation) error {
	var owner CallOwner
	if err := json.Unmarshal(raw, &owner); err != nil {
		return err
	}
	if err := owner.validate(); err != nil {
		return err
	}
	item.SourceKind = owner.Kind
	item.AuthoringCase, item.AuthoringRevision = owner.Authoring.Case, owner.Authoring.Revision
	return nil
}
