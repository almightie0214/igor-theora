package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// ConflictAnalysisQuery is a read-only observation. Proposal is present only for
// the current accepted Run; its payload is advice, never a repair or Publish grant.
type ConflictAnalysisQuery struct {
	Receipt     ConflictAnalysisReceipt
	State       NodeState
	AcceptedRun string
	Proposal    *ClaimArtifact
}

// QueryConflictAnalysis works after reopen without initializing a runtime. The
// notification scope, current projection and accepted Artifact share one snapshot.
func (r Root) QueryConflictAnalysis(ctx context.Context, project ProjectKey, notification string) (out ConflictAnalysisQuery, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(project, notification); err != nil {
		return out, err
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var raw []byte
	var task TaskID
	err = tx.QueryRowContext(ctx, "SELECT evidence,task_id FROM flow_conflict_analyses WHERE project=? AND identity=?", project, notification).Scan(&raw, &task)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out.Receipt); err != nil {
		return out, err
	}
	err = tx.QueryRowContext(ctx, `SELECT n.state,COALESCE(n.accepted_run_id,'') FROM flow_nodes n JOIN flow_tasks t ON t.project=n.project AND t.graph_id=n.graph_id AND t.graph_revision=n.graph_revision WHERE t.project=? AND t.id=? AND n.id=?`, project, task, out.Receipt.Node).Scan(&out.State, &out.AcceptedRun)
	if err != nil {
		return ConflictAnalysisQuery{}, err
	}
	if out.State == NodeSucceeded {
		outputs, err := readRunArtifacts(ctx, tx, project, out.AcceptedRun)
		if err != nil {
			return ConflictAnalysisQuery{}, err
		}
		proposal, err := readClaimArtifact(ctx, tx, project, outputs["repair_proposal"])
		if err != nil {
			return ConflictAnalysisQuery{}, err
		}
		out.Proposal = &proposal
	}
	return out, nil
}
