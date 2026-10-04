package studio

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
)

// ReplacedRuns comes from Flow's immutable new-attempt admission, under its
// current-execution guard. It is not model input or a Studio takeover permit.
// A same-Start attempt can inherit the exact cumulative account without inventing
// a terminal result for the retired executor. All unresolved usage remains held.
func replacedExecutionBudgetHead(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, head AgentRunID) (bool, error) {
	q := a.Origin.WorkExecution
	if q == nil || q.recordedAuthority || len(q.ReplacedRuns) == 0 {
		return false, nil
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=? AND project=?`, head, q.Project).Scan(&raw); err != nil {
		return false, err
	}
	var prior RunManifest
	if err := decodeManifest(head, raw, &prior); err != nil {
		return false, err
	}
	p := prior.Admission.Origin.WorkExecution
	if p == nil || !slices.Contains(q.ReplacedRuns, p.RunID) {
		return false, nil
	}
	if !sameStartReplacement(*q, p) || budgetIdentity(prior.Admission) != budgetIdentity(a) || !reflect.DeepEqual(a.Recovery, prior.Admission.Recovery) {
		return false, ErrConflict
	}
	return true, nil
}

func sameStartReplacement(q WorkExecutionRequest, p *WorkExecutionRequest) bool {
	return !q.recordedAuthority && sameWorkTask(q, p) && q.WorkUnit == p.WorkUnit && q.RunID != p.RunID && slices.Contains(q.ReplacedRuns, p.RunID) && reflect.DeepEqual(q.FreshRecovery, p.FreshRecovery) && q.BudgetReference == p.BudgetReference
}

// The original recovery seal continues to identify its source. A replacement
// execution claims the current account head separately, using Flow lineage.
func validateClaimedBudgetHead(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, head AgentRunID) error {
	if head == "" {
		return validateBudgetHead(a, head)
	}
	if replaced, err := replacedExecutionBudgetHead(ctx, tx, a, head); err != nil || replaced {
		return err
	}
	if a.Recovery != nil && a.Recovery.PreviousRun != head && a.Budget.PreviousRun == head {
		return validateContinuedRecoveryHead(ctx, tx, a, head)
	}
	return validateBudgetHead(a, head)
}

func validateContinuedRecoveryHead(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, head AgentRunID) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=? AND project=?`, head, a.Origin.WorkExecution.Project).Scan(&raw); err != nil {
		return err
	}
	var prior RunManifest
	if err := decodeManifest(head, raw, &prior); err != nil {
		return err
	}
	q, p := a.Origin.WorkExecution, prior.Admission.Origin.WorkExecution
	if !sameWorkTask(*q, p) || (q.ContextSourceRun != p.RunID && q.WorkspaceSourceRun != p.RunID) || !reflect.DeepEqual(a.Recovery, prior.Admission.Recovery) || !reflect.DeepEqual(q.FreshRecovery, p.FreshRecovery) || budgetIdentity(a) != budgetIdentity(prior.Admission) {
		return ErrConflict
	}
	return nil
}

func initializeRetiredProgress(ctx context.Context, tx *sql.Tx, source RunManifest, runs map[AgentRunID]bool, b *BudgetSummary) error {
	prior, err := loadRunBudget(ctx, tx, source.ID)
	if err != nil {
		return err
	}
	if runs[prior.CheckpointRun] {
		b.Checkpoint, b.CheckpointRun = prior.Checkpoint, prior.CheckpointRun
	}
	return nil
}

func validateRetiredAccountingEffects(ctx context.Context, tx *sql.Tx, run AgentRunID) error {
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND `+unresolvedCallIntentPredicate, run).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrConflict
	}
	// Flow admits this new attempt only after retiring its native executor and
	// checking current resource authority. A historical unknown tool result is
	// not a live local writer; its receipt and budget reservation remain intact.
	return nil
}
