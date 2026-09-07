package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// FailureDisposition distinguishes operational scope from replay permission.
// No HTTP error from the current adapter proves that execution did not happen.
// Reconciliation must also settle unknown usage before any budget is reused.
type FailureDisposition struct {
	Class                  ChatOutcome
	Scope                  string
	Action                 string
	ReconciliationRequired bool
}

func ClassifyDispatchFailure(e DispatchEvidence) FailureDisposition {
	// OAuth evidence is independent of the historical Chat projection. Unknown
	// OAuth effects must not be promoted by a legacy outcome or HTTP status.
	if e.OAuth != nil {
		if e.OAuth.NoDispatch || e.OAuth.Result.Terminal.Effect == "ended" {
			return FailureDisposition{}
		}
		return FailureDisposition{Class: EffectUnknown, Scope: "invocation", Action: "reconcile", ReconciliationRequired: true}
	}
	d := FailureDisposition{Class: e.Output.Outcome, Scope: "invocation", Action: "reconcile", ReconciliationRequired: true}
	switch e.Output.Outcome {
	case Completed, OutputLimit, Refused:
		return FailureDisposition{}
	case RateLimited:
		d.Scope, d.Action = "group", "cooldown"
	case AuthenticationFailed:
		d.Scope, d.Action = "credential", "authentication_required"
	case InvalidRequest, ContextCapacityExceeded:
		d.Action = "correct_input"
	case ProviderFailure:
		d.Scope, d.Action = "provider", "provider_backoff"
	default:
		d.Class = EffectUnknown
	}
	return d
}

// FailureAdmission is passed only to trusted Flow/Bridge composition. Evidence is
// read from the journal, never supplied by the model. Candidate remains pinned to
// the admitted model/pool. CredentialRevision identifies a repaired auth failure.
type FailureAdmission struct {
	Command            SelectionCommand
	Candidate          SelectionRoute
	CredentialRevision string
	Previous           DispatchEvidence
	Disposition        FailureDisposition
}

// checkFailureAdmission runs again before Reserve and before HTTP send. The
// callback must validate current Flow retry/resume authority, epoch/token,
// reconciliation, scope cooldown/backoff and cumulative budget (including unknown
// usage). It must not release a hold based on status alone. Nil fails closed.
// Flow owns expiry and retry counts; Studio deliberately has no retry scheduler.
func (s *Store) checkFailureAdmission(ctx context.Context, c SelectionCommand, candidate SelectionRoute, credential string, authorize func(context.Context, FailureAdmission) error) error {
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return err
	}
	origin := manifest.Admission.Origin.NodeRun
	if origin == nil {
		return ErrConflict
	}
	// Drain the reader under Store serialization so pooled SQLite readers cannot
	// race a selection/reservation commit. Flow callbacks stay outside the lock.
	var requests []FailureAdmission
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT COALESCE(r.evidence,i.evidence),s.receipt FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch JOIN studio_selections s ON s.id=i.selection ORDER BY i.rowid`)
		if e != nil {
			return e
		}
		defer rows.Close()
		requests, e = failureAdmissions(rows, c, candidate, credential, origin.Project, origin.RunID)
		return e
	})
	if err != nil {
		return err
	}
	for _, request := range requests {
		if authorize == nil {
			return ErrConflict
		}
		if err := authorize(ctx, request); err != nil {
			return err
		}
	}
	return nil
}

func failureAdmissions(rows *sql.Rows, c SelectionCommand, candidate SelectionRoute, credential, project, run string) ([]FailureAdmission, error) {
	var requests []FailureAdmission
	for rows.Next() {
		var raw, selected []byte
		if err := rows.Scan(&raw, &selected); err != nil {
			return nil, err
		}
		var e DispatchEvidence
		var selection SelectionReceipt
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(selected, &selection); err != nil {
			return nil, err
		}
		// The current dispatch's own durable intent is not a previous failure.
		if e.Dispatch == c.Dispatch {
			continue
		}
		d := ClassifyDispatchFailure(e)
		if d.Class == "" {
			continue
		}
		previous := e.Reservation.Binding
		sameScope := failureScopeMatches(d.Scope, selection, candidate, credential)
		if previous.AgentRun == string(c.Run) || (previous.Project == project && previous.RunID == run) || sameScope {
			requests = append(requests, FailureAdmission{c, candidate, credential, e, d})
		}
	}
	return requests, rows.Err()
}

func failureScopeMatches(scope string, previous SelectionReceipt, candidate SelectionRoute, credential string) bool {
	route := previous.Binding.Route
	switch scope {
	case "group":
		return route.Provider == candidate.Provider && route.Group == candidate.Group
	case "credential":
		return route.Account == candidate.Account && previous.CredentialRevision == credential
	case "provider":
		return route.Provider == candidate.Provider
	default:
		return false
	}
}
