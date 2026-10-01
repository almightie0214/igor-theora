package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// FailureDisposition distinguishes operational scope from replay permission.
// No HTTP error from the current adapter proves that execution did not happen.
// Reconciliation must also settle unknown usage before any budget is reused.
type FailureDisposition struct {
	Class                  InvocationOutcome
	Scope                  string
	Action                 string
	ReconciliationRequired bool
}

func ClassifyDispatchFailure(e DispatchEvidence) FailureDisposition {
	if quotaDispatch(e) {
		return FailureDisposition{Class: RateLimited, Scope: "group", Action: "wait", ReconciliationRequired: e.Invocation == nil || !e.Invocation.NoDispatch && e.Invocation.Result.Terminal.Effect != "ended"}
	}
	if e.Invocation != nil && (e.Invocation.NoDispatch || e.Invocation.Result.Terminal.Effect == "ended") {
		return FailureDisposition{}
	}
	return FailureDisposition{Class: EffectUnknown, Scope: "invocation", Action: "reconcile", ReconciliationRequired: true}
}

// FailureAdmission is passed only to trusted Flow/Bridge composition. Evidence is
// read from the journal, never supplied by the model. Candidate remains pinned to
// the admitted model/pool. CredentialRevision identifies a repaired auth failure.
type FailureAdmission struct {
	Current            CallBinding
	UsageSettled       bool
	Command            SelectionCommand
	Candidate          SelectionRoute
	CredentialRevision string
	Previous           DispatchEvidence
	Disposition        FailureDisposition
}

// checkFailureAdmission rejects replacement while Studio still lacks terminal
// evidence or settled usage for an earlier operation in the same scope.
func (s *Store) checkFailureAdmission(ctx context.Context, c SelectionCommand, candidate SelectionRoute, credential string) error {
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return err
	}
	origin := manifest.Admission.Origin.WorkExecution
	if origin == nil {
		return ErrConflict
	}
	current := originExecutionClaim(origin)
	if c.Claim != nil {
		current = *c.Claim
	}
	if current.Project != origin.Project || current.RunID != origin.RunID {
		return ErrConflict
	}
	// Drain the reader under Store serialization so pooled SQLite readers cannot
	// race a selection/reservation commit. Flow callbacks stay outside the lock.
	var requests []FailureAdmission
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT COALESCE(r.evidence,i.evidence),s.receipt FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' JOIN studio_selections s ON s.id=i.selection ORDER BY i.rowid`)
		if e != nil {
			return e
		}
		defer rows.Close()
		requests, e = failureAdmissions(rows, c, candidate, credential, origin.Project, origin.RunID)
		if e != nil {
			return e
		}
		if e = rows.Close(); e != nil {
			return e
		}
		return applyFailureRetryEvidence(ctx, tx, requests)
	})
	if err != nil {
		return err
	}
	usageSettled := s.failureUsageSettled(ctx, c)
	for _, request := range requests {
		request.Current = CallBinding{Project: origin.Project, RunID: origin.RunID, ClaimToken: current.ClaimToken, Epoch: current.Epoch, AgentRun: string(c.Run), Invocation: c.Invocation, Dispatch: c.Dispatch, Route: candidate}
		request.UsageSettled = usageSettled
		if request.Disposition.ReconciliationRequired || !request.UsageSettled {
			return ErrConflict
		}
	}
	a, err := s.Account(ctx, AccountID(candidate.Account))
	if err != nil {
		return err
	}
	// Keep the authorization-to-send boundary free of remote observation I/O.
	// Only an actual failed call in this run can require a quota check.
	reason, err := s.quotaStatus(ctx, c.Run, a.Spec.QuotaGroup, time.Now())
	if err != nil || reason == "" {
		return err
	}
	return selectionFailure(ErrAccountUnavailable, reason)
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
		previous := e.Operation.Binding
		sameScope := failureScopeMatches(d.Scope, selection, candidate, credential)
		if previous.AgentRun == string(c.Run) || (previous.Project == project && previous.RunID == run) || sameScope {
			requests = append(requests, FailureAdmission{Command: c, Candidate: candidate, CredentialRevision: credential, Previous: e, Disposition: d})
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

// Apply only the original owner's authenticated local retry disposition. This
// does not confirm provider termination or usage; current budget/effect admission
// remains independent.
func applyFailureRetryEvidence(ctx context.Context, tx *sql.Tx, requests []FailureAdmission) error {
	for i := range requests {
		request := &requests[i]
		if request.Disposition.Class != EffectUnknown {
			continue
		}
		previous := request.Previous
		retried, err := checkpointRetryRecord(ctx, tx, AgentRunID(previous.Operation.Binding.AgentRun), previous.Dispatch)
		if err != nil {
			return err
		}
		if retried {
			request.Disposition.ReconciliationRequired = false
		}
	}
	return nil
}
