package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

func persistIntegrationConfirmation(ctx context.Context, tx *sql.Tx, i IntegrationIntent, q ExecutionRequest, e IntegrationConfirmationEvidence) (IntegrationConfirmationReceipt, error) {
	out := IntegrationConfirmationReceipt{Evidence: e, Task: q.Task}
	payload := canonicalJSON(e)
	c := SettleCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: i.Identity, Class: "success", Outcome: string(DevelopmentRefConfirmed), EffectState: "settled", Outputs: []ArtifactOutput{{Port: "publication", Type: "flow.development.publication_result", Payload: payload, Digest: sha256.Sum256(payload)}}}
	c.Completion = &CompletionEvidence{Commit: i.Candidate.Binding.Commit, Tree: i.Candidate.Binding.Tree, Evidence: []string{"integration:" + i.Identity}}
	if err := persistWorkUnitCompletion(ctx, tx, c, q); err != nil {
		return out, err
	}
	// Project the separately accepted owner result without rewriting the Run's
	// immutable terminal evidence. Outstanding operations remain independently
	// visible to current queries and keep their original protection.
	if err := persistCurrentResult(ctx, tx, c); err != nil {
		return out, err
	}
	artifacts := SettleReceipt{Artifacts: make(map[string]ArtifactBinding)}
	if err := persistArtifacts(ctx, tx, c, &artifacts); err != nil {
		return out, err
	}
	out.Artifacts = artifacts.Artifacts
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_integration_settlements(intent,outcome,evidence) VALUES(?,'ref_confirmed',?)", i.Identity, canonicalJSON(out)); err != nil {
		return out, err
	}
	// Reconciliation is separate from a Run's immutable terminal result. A live
	// owner is revoked, not granted a synthetic executor success after its lease.
	if _, err := tx.ExecContext(ctx, "UPDATE flow_runs SET state='interrupted' WHERE project=? AND id=? AND state='running'", q.Project, q.RunID); err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE flow_nodes SET state='succeeded',accepted_run_id=?,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", q.RunID, canonicalJSON([]DecisionReason{{Code: "ref_confirmed"}}), q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node); err != nil {
		return out, err
	}
	if err := settleConfirmationResources(ctx, tx, i); err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_integration_releases(reservation,source_run,evidence) VALUES(?,?,?)", i.Reservation, q.RunID, canonicalJSON(IntegrationReservationReceipt{Reservation: i.Reservation, Released: true})); err != nil {
		return out, err
	}
	_, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=0 WHERE identity=?", i.Reservation)
	return out, err
}

func settleConfirmationResources(ctx context.Context, tx *sql.Tx, i IntegrationIntent) error {
	q := i.Request
	unknown, err := unresolvedObservedCalls(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&raw)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	var resources ExecutionResources
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &resources); err != nil {
			return err
		}
	}
	// Ref observation does not prove private workspace/process cleanup. Keep those
	// exact leases quarantined; only a target-only Git executor slot can be freed.
	unknown = unknown || len(resources.WritePaths) > 0 || len(resources.EffectKeys) == 0
	for _, key := range resources.EffectKeys {
		if key != i.Candidate.IntegrationGitTargetKey {
			unknown = true
		}
	}
	query := "DELETE FROM flow_claims WHERE project=? AND run_id=? AND epoch=? AND claim_token=?"
	if unknown {
		query = "UPDATE flow_claims SET state='quarantined' WHERE project=? AND run_id=? AND epoch=? AND claim_token=?"
	}
	_, err = tx.ExecContext(ctx, query, q.Project, q.RunID, q.Epoch, q.ClaimToken)
	return err
}

func unresolvedObservedCalls(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (bool, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt FROM flow_execution_observations WHERE project=? AND run_id=?`, project, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var receipt ExecutionObservationReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return false, err
	}
	for _, call := range receipt.Calls {
		if call.State == "effect_unknown" {
			return true, nil
		}
	}
	return false, nil
}

// A confirmed leaf reads effect acceptance independently of terminal Run history.
func loadConfirmedOutputs(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, n *NodeSnapshot) (bool, error) {
	ownerConfirmed, err := loadOperationConfirmedOutputs(ctx, tx, project, run, n)
	if err != nil || ownerConfirmed {
		return ownerConfirmed, err
	}
	var outcome string
	err = tx.QueryRowContext(ctx, `SELECT s.outcome FROM flow_integration_intents i JOIN flow_integration_settlements s ON s.intent=i.identity WHERE i.project=? AND i.run_id=? AND s.outcome IN ('ref_confirmed','head_changed')`, project, run).Scan(&outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	n.Outcome = outcome
	n.Outputs, err = readRunArtifacts(ctx, tx, project, run)
	return true, err
}
