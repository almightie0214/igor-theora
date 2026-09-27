package flow

import (
	"context"
	"database/sql"
	"errors"
)

var ErrTaskCompletionStageUnsupported = errors.New("task_completion_stage_requires_owner_recovery")

// WorkRecoveryBinding carries Flow-issued accounting provenance independently
// of workspace or checkpoint continuity. It never contains an account ID.
type WorkRecoveryBinding struct {
	Project, Goal, Task   string
	SourceNode, SourceRun string
	DecisionID            string
	Sources               []WorkRecoverySource
}

type WorkRecoverySource struct {
	Node string
	Runs []string
}

// TaskCompletionOwnerEvidence is trusted owner composition, never API input.
// Studio has verified accounting and Crew has verified current authority.
type TaskCompletionOwnerEvidence struct {
	FreshEligible     bool
	ContinuationReady bool
	Sources           []WorkRecoverySource
}

// TaskCompletionRecoveryItem composes owner facts for durable Maestro delivery.
// A missing command is a named observation wait, never permission to execute.
type TaskCompletionRecoveryItem struct {
	Observation                  TaskCompletionObservation
	Command                      *TaskCompletionRecoveryCommand `json:",omitempty"`
	Owner, Reason, WakeCondition string
}

type TaskCompletionRecoveryCommand struct {
	Project                       ProjectKey
	Goal                          GoalID
	Task                          TaskID
	CommandID, PathReference      string
	ExpectedRevision              GraphRevision
	IntentDigest                  [32]byte
	ScopeRevision, HoldGeneration uint64
	SourceNode                    NodeID
	SourceRun                     string
	ResultDigest                  [32]byte
	OwnerEvidence                 *TaskCompletionOwnerEvidence `json:"-"`
}

type TaskCompletionRecoveryReceipt struct {
	Kind, Reference string
	Continued       bool
	SourceRun       string
	Revision        GraphRevision
	Implement       NodeID
	Recovery        WorkRecoveryBinding
}

// LookupTaskCompletionRecovery resolves a lost response before reopening mutable
// owner observations. A stored receipt grants no new dispatch authority.
func (r Root) LookupTaskCompletionRecovery(ctx context.Context, c TaskCompletionRecoveryCommand) (out TaskCompletionRecoveryReceipt, found bool, err error) {
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, false, err
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var lookupErr error
		found, lookupErr = loadCommandReceipt(ctx, tx, c.Project, c.CommandID, commandDigest("task_completion_recovery", c), &out)
		return lookupErr
	})
	return
}

func (r Root) RecoverTaskCompletion(ctx context.Context, c TaskCompletionRecoveryCommand) (TaskCompletionRecoveryReceipt, error) {
	var out TaskCompletionRecoveryReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("task_completion_recovery", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, Node: c.SourceNode, RunID: c.SourceRun}
		b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		q.ExecutionGraph = g.Revision
		recovery, err := validateTaskCompletionRestart(ctx, tx, c, b, g)
		if err != nil {
			return err
		}
		out, err = applyTaskCompletionRecovery(ctx, tx, c, q, b, g, snapshot, recovery, digest, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.PathReference, c.SourceRun, digest, out)
	})
	if err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	return out, nil
}

func applyTaskCompletionRecovery(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, b GoalBundle, g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, recovery WorkRecoveryBinding, digest [32]byte, capacity int) (TaskCompletionRecoveryReceipt, error) {
	if c.OwnerEvidence.ContinuationReady {
		resume := ResumeReceipt{Resumed: true, RunID: c.SourceRun}
		_, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: c.SourceRun})
		if errors.Is(err, ErrResumeDenied) {
			resume, err = taskCompletionPendingResume(ctx, tx, q, g)
		}
		if err == nil {
			return continueTaskCompletion(ctx, tx, c, q, b, g, resume, capacity)
		}
		if !errors.Is(err, ErrResumeDenied) || !c.OwnerEvidence.FreshEligible {
			return TaskCompletionRecoveryReceipt{}, err
		}
	}
	next, plan, err := buildTaskCompletionRestart(ctx, tx, q, b, g, snapshot, digest)
	if err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	out := TaskCompletionRecoveryReceipt{Kind: "task_completion_restart", Reference: c.PathReference, SourceRun: c.SourceRun, Revision: lineageTask(next, c.Task).Graph.Revision, Implement: plan.AddNodes[0].ID, Recovery: recovery}
	if err = persistTaskCompletionRestart(ctx, tx, q, out); err != nil {
		return out, err
	}
	return out, settleProjections(ctx, tx, q, capacity)
}

func persistTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, receipt TaskCompletionRecoveryReceipt) error {
	// Operational recovery is new work, not a replenishment of retry authority.
	_, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET retry_count=(SELECT retry_count FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?) WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node, q.Project, receipt.Revision.ID, receipt.Revision.Revision, receipt.Implement)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, receipt.Implement, q.RunID, canonicalJSON(receipt))
	return err
}
