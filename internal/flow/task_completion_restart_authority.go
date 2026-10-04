package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
)

func validateTaskCompletionRestart(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, b GoalBundle, g WorkflowSpecification) (WorkRecoveryBinding, error) {
	out, err := validateTaskCompletionRecoverySource(ctx, tx, c, b, g)
	if err != nil {
		return out, err
	}
	if c.OwnerEvidence == nil || (!c.OwnerEvidence.FreshEligible && !c.OwnerEvidence.ContinuationReady) || !reflect.DeepEqual(out.Sources, c.OwnerEvidence.Sources) {
		return out, ErrExecutionResumeBlocked
	}
	return out, nil
}
func validateTaskCompletionRecoverySource(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, b GoalBundle, g WorkflowSpecification) (WorkRecoveryBinding, error) {
	var out WorkRecoveryBinding
	if g.WorkflowRun != c.ExpectedWorkflowRun {
		return out, ErrRevisionConflict
	}
	if TaskIntentDigest(b, lineageTask(b, c.Task)) != c.IntentDigest {
		return out, ErrExecutionStartStale
	}
	if err := validateTaskCompletionIntent(ctx, tx, c); err != nil {
		return out, err
	}
	// An intent can survive a stop before its Git operation was reserved. Studio
	// Session/operation absence is not proof that this Publish work is lost. Keep
	// its current leaf and resources for exact-ref owner reconciliation on Start.
	var publicationPending bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_integration_intents i WHERE i.project=? AND i.run_id=? AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements s WHERE s.intent=i.identity))`, c.Project, c.SourceRun).Scan(&publicationPending); err != nil {
		return out, err
	}
	if publicationPending {
		return out, ErrIntegrationReconciliationRequired
	}
	source, ok := developmentBinding(g, c.SourceWork)
	if ok && source.Retired {
		return out, ErrRevisionConflict
	}
	return loadTaskCompletionRecoveryBinding(ctx, tx, c, b)
}

// QueryTaskCompletionRecoveryBinding supplies the same owner-derived flat
// provenance that the final transaction verifies, including unadmitted attempts.
func (r Root) QueryTaskCompletionRecoveryBinding(ctx context.Context, c TaskCompletionRecoveryCommand) (out WorkRecoveryBinding, err error) {
	_, err = r.queryRuntime(ctx, c.Project, c.Goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		var e error
		out, e = loadTaskCompletionRecoveryBinding(ctx, tx, c, runtime.Snapshot.Bundle)
		return e
	})
	return
}

func loadTaskCompletionRecoveryBinding(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, b GoalBundle) (WorkRecoveryBinding, error) {
	var out WorkRecoveryBinding
	graph := lineageTask(b, c.Task).Workflow.WorkflowRun
	out = WorkRecoveryBinding{Project: string(c.Project), Goal: string(c.Goal), Task: string(c.Task), SourceWork: string(c.SourceWork), SourceRun: c.SourceRun, DecisionID: c.CommandID}
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkUnit: c.SourceWork}
	if err := loadTaskCompletionRestartLineage(ctx, tx, &q); err != nil {
		return out, err
	}
	if q.FreshRecovery != nil {
		out.Sources = q.FreshRecovery.Sources
	}
	accounting, err := taskCompletionFixAccountingSource(ctx, tx, c, lineageTask(b, c.Task).Workflow)
	if err != nil {
		return out, err
	}
	if accounting != "" && !slices.ContainsFunc(out.Sources, func(source WorkRecoverySource) bool { return source.WorkUnit == string(accounting) }) {
		out.Sources = append([]WorkRecoverySource{{WorkUnit: string(accounting)}}, out.Sources...)
	}
	out.Sources = append(out.Sources, WorkRecoverySource{WorkUnit: string(c.SourceWork)})
	seen := map[string]bool{}
	for i := range out.Sources {
		source := &out.Sources[i]
		if seen[source.WorkUnit] {
			return out, ErrInvalidResult
		}
		seen[source.WorkUnit] = true
		var err error
		source.Runs, err = recoverySourceRuns(ctx, tx, c.Project, graph, source.WorkUnit)
		if err != nil {
			return out, err
		}
		if len(source.Runs) == 0 {
			return out, ErrInvalidResult
		}
		slices.Sort(source.Runs)
	}
	var latest string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? ORDER BY execution_sequence DESC LIMIT 1`, c.Project, graph, c.SourceWork).Scan(&latest); err != nil {
		return out, err
	}
	source, err := readCompletionSource(ctx, tx, c.Project, latest, DevelopmentImplement)
	if err != nil {
		return out, err
	}
	if latest != c.SourceRun || source.ResultDigest != c.ResultDigest || c.ResultDigest == ([32]byte{}) {
		return out, ErrStaleRun
	}
	return out, nil
}

func validateTaskCompletionIntent(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand) error {
	paths, err := loadTaskCompletionPaths(ctx, tx, c.Project)
	if err != nil {
		return err
	}
	ref := ScopeTaskRef{Goal: c.Goal, Task: c.Task}
	index := slices.IndexFunc(paths, func(p TaskCompletionPath) bool { return p.Ref == ref })
	if index < 0 {
		return ErrExecutionStartStale
	}
	path := paths[index]
	if path.Reference != c.PathReference || path.IntentDigest != c.IntentDigest || path.HoldGeneration != c.HoldGeneration {
		return ErrExecutionStartStale
	}
	scope, _, err := ownerContinuationAdmission(ctx, tx, c.Project, c.Goal, c.Task)
	if err != nil {
		return err
	}
	if scope.Revision != c.ScopeRevision {
		return ErrExecutionStartStale
	}
	held, err := effectiveExecutionHold(ctx, tx, c.Project, c.Goal, c.Task)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND json_extract(evidence,'$.Kind')='execution_start' AND EXISTS(SELECT 1 FROM json_each(evidence,'$.Paths') p WHERE json_extract(p.value,'$.Reference')=?) ORDER BY sequence DESC LIMIT 1`, c.Project, c.PathReference).Scan(&raw)
	if err != nil {
		return err
	}
	var start ExecutionStartReceipt
	if err = json.Unmarshal(raw, &start); err != nil {
		return err
	}
	hold, err := loadExecutionHold(ctx, tx, start.Target)
	if err != nil {
		return err
	}
	if hold.Active || hold.Generation != c.HoldGeneration {
		return ErrExecutionStartStale
	}
	return nil
}
