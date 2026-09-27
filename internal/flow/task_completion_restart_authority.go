package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
)

func validateTaskCompletionRestart(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, b GoalBundle, g ExecutionGraph) (WorkRecoveryBinding, error) {
	var out WorkRecoveryBinding
	if g.Revision != c.ExpectedRevision {
		return out, ErrRevisionConflict
	}
	if TaskIntentDigest(b, lineageTask(b, c.Task)) != c.IntentDigest {
		return out, ErrExecutionStartStale
	}
	if err := validateTaskCompletionIntent(ctx, tx, c); err != nil {
		return out, err
	}
	source, ok := developmentBinding(g, c.SourceNode)
	if !ok || source.Stage != DevelopmentImplement {
		return out, ErrTaskCompletionStageUnsupported
	}
	if source.Retired {
		return out, ErrRevisionConflict
	}
	return taskCompletionRecoveryBinding(ctx, tx, c, b)
}

func taskCompletionRecoveryBinding(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, b GoalBundle) (WorkRecoveryBinding, error) {
	out, err := loadTaskCompletionRecoveryBinding(ctx, tx, c, b)
	if err != nil {
		return out, err
	}
	if c.OwnerEvidence == nil || (!c.OwnerEvidence.FreshEligible && !c.OwnerEvidence.ContinuationReady) || !reflect.DeepEqual(out.Sources, c.OwnerEvidence.Sources) {
		return out, ErrExecutionResumeBlocked
	}
	return out, nil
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
	lineage, err := loadTaskCompletionLineage(ctx, tx, b, c.Task)
	if err != nil {
		return out, err
	}
	out = WorkRecoveryBinding{Project: string(c.Project), Goal: string(c.Goal), Task: string(c.Task), SourceNode: string(c.SourceNode), SourceRun: c.SourceRun, DecisionID: c.CommandID}
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, Node: c.SourceNode}
	if err = loadTaskCompletionRestartLineage(ctx, tx, &q); err != nil {
		return out, err
	}
	if q.FreshRecovery != nil {
		out.Sources = q.FreshRecovery.Sources
	}
	out.Sources = append(out.Sources, WorkRecoverySource{Node: string(c.SourceNode)})
	seen := map[string]bool{}
	for i := range out.Sources {
		source := &out.Sources[i]
		if seen[source.Node] {
			return out, ErrInvalidResult
		}
		seen[source.Node] = true
		source.Runs = nil
		for _, run := range lineage.Runs {
			if string(run.Node) == source.Node {
				source.Runs = append(source.Runs, run.Run)
			}
		}
		if len(source.Runs) == 0 {
			return out, ErrInvalidResult
		}
		slices.Sort(source.Runs)
	}
	var latest TaskCompletionRun
	for _, run := range lineage.Runs {
		if run.Node == c.SourceNode {
			latest = run
		}
	}
	if latest.Run != c.SourceRun || latest.ResultDigest != c.ResultDigest || c.ResultDigest == ([32]byte{}) {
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
