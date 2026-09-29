package flow

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

type TaskCompletionKind string

const (
	CompletionActive   TaskCompletionKind = "active"
	CompletionWait     TaskCompletionKind = "wait"
	CompletionRecovery TaskCompletionKind = "recovery"
)

// TaskCompletionPath is an immutable Start decision, not claim authority. A
// recovery path is a durable Flow obligation, even without a source Run.
type TaskCompletionPath struct {
	Ref            ScopeTaskRef
	WorkflowRun    string
	IntentDigest   [32]byte
	ScopeRevision  uint64
	HoldGeneration uint64
	Kind           TaskCompletionKind
	Owner          string
	Reason         string
	Reference      string
	Sources        []ExecutionStartSource
}

// TaskCompletionObservation separates the original journal decision from the
// current execution shape. A prior active receipt never means active forever.
type TaskCompletionObservation struct {
	Path        TaskCompletionPath
	WorkflowRun string
	Kind        TaskCompletionKind
	Reason      string
}

type TaskCompletionRun struct {
	Run              string
	WorkUnit         WorkID
	WorkflowRun      string
	State            string
	ResultDigest     [32]byte
	CheckpointDigest [32]byte
	Class            string
	Reason           string
	EffectState      string
	ExecutorKey      string
	Stage            DevelopmentStage
}

type TaskCompletionLineage struct {
	Project      ProjectKey
	Ref          ScopeTaskRef
	WorkflowRun  string
	IntentDigest [32]byte
	Runs         []TaskCompletionRun
}

// QueryTaskCompletionLineage includes retired Graph revisions and exhausted
// investigations. It supplies owner facts and does not grant continuation.
func (r Root) QueryTaskCompletionLineage(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) (out TaskCompletionLineage, err error) {
	_, err = r.queryRuntime(ctx, project, goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		var loadErr error
		out, loadErr = loadTaskCompletionLineage(ctx, tx, runtime.Snapshot.Bundle, task)
		return loadErr
	})
	return out, err
}

func attachTaskCompletionPaths(ctx context.Context, tx *sql.Tx, command StartExecutionCommand, members []ScopeTaskRef, rt *runtimeState, receipt *ExecutionStartReceipt) error {
	snapshot, index, _, err := executionStartSnapshot(ctx, tx, ExecutionStartPreviewRequest{Target: command.Target, Mode: command.Mode}, rt)
	if err != nil {
		return err
	}
	for _, ref := range members {
		lineage, err := completionLineageFromSnapshot(ctx, tx, snapshot, ref)
		if err != nil {
			return err
		}
		path := TaskCompletionPath{Ref: ref, WorkflowRun: lineage.WorkflowRun, IntentDigest: lineage.IntentDigest, ScopeRevision: receipt.ScopeRevision, HoldGeneration: receipt.HoldGeneration, Owner: "flow"}
		path.Kind, path.Reason, err = observeTaskCompletion(ctx, tx, command.Target.Project, ref, snapshot, index)
		if err != nil {
			return err
		}
		if path.Kind == CompletionRecovery {
			path.Owner = "flow"
		}
		for _, run := range lineage.Runs {
			path.Sources = append(path.Sources, ExecutionStartSource{Run: run.Run, ResultDigest: run.ResultDigest})
		}
		identity := commandDigest("task_completion_path", struct {
			Command string
			Path    TaskCompletionPath
		}{command.CommandID, path})
		path.Reference = fmt.Sprintf("completion:%x", identity[:])
		receipt.Paths = append(receipt.Paths, path)
	}
	return nil
}

func observeTaskCompletion(ctx context.Context, tx *sql.Tx, project ProjectKey, ref ScopeTaskRef, snapshot scopePreviewSnapshot, index map[ScopeTaskRef]scopeTask) (TaskCompletionKind, string, error) {
	task, exists := index[ref]
	if !exists {
		return CompletionRecovery, "task_source_missing", nil
	}
	held, err := effectiveExecutionHold(ctx, tx, project, ref.Goal, ref.Task)
	if err != nil {
		return "", "", err
	}
	if held {
		return CompletionWait, "execution_held", nil
	}
	if len(scopeActiveRuns(task)) != 0 {
		return CompletionActive, "execution_active", nil
	}
	if snapshot.Control.Paused {
		return CompletionWait, "execution_paused", nil
	}
	for _, parent := range task.parents {
		if index[parent].state != TaskSucceeded {
			return CompletionWait, "waiting_dependency", nil
		}
	}
	_, reason, err := scopeClaimAdmission(ctx, tx, project)
	if err != nil || reason != "" {
		return CompletionWait, reason, err
	}
	if task.state == TaskParked || task.state == TaskFailed || task.state == TaskSkipped {
		return CompletionRecovery, "completion_source_required", nil
	}
	return CompletionWait, "scheduler_admission", nil
}

// QueryTaskCompletionPaths reads the latest committed Start per selected,
// unfinished Task. Repeated reads retain the same obligation reference.
func (r Root) QueryTaskCompletionPaths(ctx context.Context, project ProjectKey) (out []TaskCompletionObservation, err error) {
	if !validExecutionTargetID(project) {
		return nil, invalid(InvalidScope, "completion.project", "valid Project required")
	}
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		snapshot, index, _, err := executionStartSnapshot(ctx, tx, ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetProject, Project: project}}, &r.store.runtime)
		if err != nil {
			return err
		}
		paths, err := loadTaskCompletionPaths(ctx, tx, project)
		if err != nil {
			return err
		}
		for _, path := range paths {
			task, current := index[path.Ref]
			if !current || !slices.Contains(snapshot.Members, path.Ref) || task.state == TaskSucceeded {
				continue
			}
			kind, reason, err := observeTaskCompletion(ctx, tx, project, path.Ref, snapshot, index)
			if err != nil {
				return err
			}
			out = append(out, TaskCompletionObservation{Path: path, WorkflowRun: task.task.Workflow.WorkflowRun, Kind: kind, Reason: reason})
		}
		return nil
	})
	return out, err
}
