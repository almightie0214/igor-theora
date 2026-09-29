package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Adapter selection supplies provider resource facts. The common journal binds
// them to the admitted invocation and its operation without inventing credentials.
func saveInvocationSelectionTx(ctx context.Context, tx *sql.Tx, c SelectionCommand, request []byte, selected SelectionReceipt) error {
	if err := checkRun(ctx, tx, c.Lane, c.Run); err != nil {
		return err
	}
	admission, err := sessionAdmissionTx(ctx, tx, c.Run)
	if err != nil {
		return err
	}
	var supervisor []byte
	err = tx.QueryRowContext(ctx, `SELECT crew FROM studio_token_invocations WHERE invocation=? AND run_id=?`, c.Invocation, c.Run).Scan(&supervisor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if supervisor != nil {
		admission.Crew = supervisor
	}
	var material struct{ Route admittedRoute }
	if err = json.Unmarshal(admission.Crew, &material); err != nil {
		return err
	}
	b := selected.Binding
	claim := originExecutionClaim(admission.Origin.WorkExecution)
	if c.Claim != nil {
		claim = *c.Claim
	}
	expected := CallBinding{Project: claim.Project, CommandID: selected.ID, RunID: claim.RunID, ClaimToken: claim.ClaimToken, Epoch: claim.Epoch, AgentRun: string(c.Run), Invocation: selectionAttemptIdentity(c.Invocation, c.Attempt), Dispatch: selectionAttemptIdentity(c.Dispatch, c.Attempt), Route: b.Route}
	expected.Route.Provider, expected.Route.Model = material.Route.Provider, material.Route.Model
	if b != expected {
		return ErrConflict
	}

	raw, err := json.Marshal(selected)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_selections VALUES(?,?,?,?,?,?,?,?,?,?)`, selected.ID, c.Run, c.Invocation, c.Dispatch, selected.Policy.Provider, selected.Policy.Revision, selected.Cursor, request, raw, c.Attempt); err != nil {
		return err
	}
	operation, err := json.Marshal(CallOperation{OperationID: selected.ID, Binding: b})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_call_operations VALUES(?,?)`, selected.ID, operation)
	return err
}

// Every adapter commits this common intent only after its transport/capacity
// admission. Missing responses retain an unresolved effect; a Session never
// authorizes replay of an invocation merely because its input was prepared.
func saveInvocationIntentTx(ctx context.Context, tx *sql.Tx, lane LaneRef, run AgentRunID, out DispatchEvidence) error {
	if out.Invocation == nil {
		return ErrConflict
	}
	if err := checkContextLoopFence(ctx, tx, run); err != nil {
		return err
	}
	if err := checkRun(ctx, tx, lane, run); err != nil {
		return err
	}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? AND `+unresolvedCallIntentPredicate, run).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrConflict
	}
	if err := oauthDispatchBudget(ctx, tx, run, out.Invocation.Request); err != nil {
		return err
	}
	if err := validateInvocationReservationTx(ctx, tx, run, out); err != nil {
		return err
	}
	if out.Invocation.Request.OutputContract != "token_assessment" {
		if err := validateInvocationContextBindingTx(ctx, tx, lane, run, out.Binding); err != nil {
			return err
		}
	}
	if err := reauthorizeInvocationRetrieval(ctx, tx, lane.Room.Project, out.Invocation.Request); err != nil {
		return err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_http_intents(dispatch,run_id,selection,evidence) VALUES(?,?,?,?)`, out.Dispatch, run, out.Operation.OperationID, raw); err != nil {
		return err
	}
	if err = recordIncludedRetrievalTx(ctx, tx, run, out.Invocation.Request); err != nil {
		return err
	}
	return recordDispatchProjection(ctx, tx, out.Operation.Binding, "intent", EvidenceInvocation, raw)
}

func captureInvocationResponse(out *InvocationDispatchEvidence, events []InvocationEvent, mappings []NativeCallMapping) error {
	_, digest, err := CanonicalInvocationEvidence(out.Request, events)
	if err != nil {
		return err
	}
	result, err := AssembleInvocation(out.Request, events)
	if err != nil {
		return err
	}
	out.Events, out.Result, out.Mappings, out.EvidenceDigest = events, result, mappings, digest
	return nil
}

func validateInvocationReservationTx(ctx context.Context, tx *sql.Tx, run AgentRunID, out DispatchEvidence) error {
	var selectedRaw, operationRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT s.receipt,o.receipt FROM studio_selections s JOIN studio_call_operations o ON o.selection=s.id WHERE s.id=? AND s.run_id=?`, out.Operation.OperationID, run).Scan(&selectedRaw, &operationRaw); err != nil {
		return err
	}
	var selected SelectionReceipt
	var operation CallOperation
	if json.Unmarshal(selectedRaw, &selected) != nil || json.Unmarshal(operationRaw, &operation) != nil || operation != out.Operation {
		return ErrConflict
	}
	if _, err := callOperationIdentity(run, out.Dispatch, selected, out); err != nil {
		return err
	}
	return nil
}
