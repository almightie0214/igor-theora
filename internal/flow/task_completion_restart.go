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
	SourceRuns            []string
}

// TaskCompletionFreshEvidence is trusted owner composition, never API input.
// Studio has verified accounting and Crew has verified current authority.
type TaskCompletionFreshEvidence struct {
	FreshEligible bool
	SourceRuns    []string
}

type RestartTaskCompletionCommand struct {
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
	OwnerEvidence                 *TaskCompletionFreshEvidence `json:"-"`
}

type TaskCompletionRestartReceipt struct {
	Kind, Reference string
	Revision        GraphRevision
	Implement       NodeID
	Recovery        WorkRecoveryBinding
}

// LookupTaskCompletionRestart resolves a lost response before reopening mutable
// owner observations. A stored receipt grants no new dispatch authority.
func (r Root) LookupTaskCompletionRestart(ctx context.Context, c RestartTaskCompletionCommand) (out TaskCompletionRestartReceipt, found bool, err error) {
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, false, err
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var lookupErr error
		found, lookupErr = loadCommandReceipt(ctx, tx, c.Project, c.CommandID, commandDigest("task_completion_restart", c), &out)
		return lookupErr
	})
	return
}

func (r Root) RestartTaskCompletion(ctx context.Context, c RestartTaskCompletionCommand) (TaskCompletionRestartReceipt, error) {
	var out TaskCompletionRestartReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("task_completion_restart", c)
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
		next, plan, err := buildTaskCompletionRestart(ctx, tx, q, b, g, snapshot, digest)
		if err != nil {
			return err
		}
		if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
			return err
		}
		out = TaskCompletionRestartReceipt{Kind: "task_completion_restart", Reference: c.PathReference, Revision: lineageTask(next, c.Task).Graph.Revision, Implement: plan.AddNodes[0].ID, Recovery: recovery}
		if err = persistTaskCompletionRestart(ctx, tx, q, out); err != nil {
			return err
		}
		if err = settleProjections(ctx, tx, q, r.store.runtime.policy.Capacity); err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.PathReference, c.SourceRun, digest, out)
	})
	if err != nil {
		return TaskCompletionRestartReceipt{}, err
	}
	return out, nil
}

func persistTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, receipt TaskCompletionRestartReceipt) error {
	// Operational recovery is new work, not a replenishment of retry authority.
	_, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET retry_count=(SELECT retry_count FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?) WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node, q.Project, receipt.Revision.ID, receipt.Revision.Revision, receipt.Implement)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, receipt.Implement, q.RunID, canonicalJSON(receipt))
	return err
}
