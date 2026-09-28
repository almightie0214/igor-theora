package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

func (r Root) recoverTaskCompletions(ctx context.Context, project ProjectKey, evidence func(context.Context, TaskCompletionRecoveryCommand) (TaskCompletionOwnerEvidence, error)) error {
	paths, err := r.QueryTaskCompletionPaths(ctx, project)
	if err != nil {
		return err
	}
	scope, err := r.QueryExecutionScope(ctx, project)
	if err != nil {
		return err
	}
	for _, observation := range paths {
		if observation.Kind != CompletionRecovery {
			continue
		}
		command, commandErr := r.taskCompletionRecoveryCommand(ctx, project, scope.Revision, observation)
		if commandErr != nil {
			continue
		}
		owner, ownerErr := evidence(ctx, command)
		if ownerErr != nil {
			continue
		}
		command.OwnerEvidence = &owner
		if _, err = r.RecoverTaskCompletion(ctx, command); err != nil && !errors.Is(err, ErrResumeDenied) && !errors.Is(err, ErrExecutionResumeBlocked) && !errors.Is(err, ErrIntegrationReconciliationRequired) {
			return err
		}
	}
	return nil
}

func (r Root) taskCompletionRecoveryCommand(ctx context.Context, project ProjectKey, scope uint64, observation TaskCompletionObservation) (TaskCompletionRecoveryCommand, error) {
	path := observation.Path
	c := TaskCompletionRecoveryCommand{Project: project, Goal: path.Ref.Goal, Task: path.Ref.Task, PathReference: path.Reference, ExpectedRevision: observation.Graph, IntentDigest: path.IntentDigest, ScopeRevision: scope, HoldGeneration: path.HoldGeneration}
	lineage, err := r.QueryTaskCompletionLineage(ctx, project, c.Goal, c.Task)
	if err != nil {
		return c, err
	}
	bundle, err := r.QueryBundle(ctx, project, c.Goal, 0)
	if err != nil {
		return c, err
	}
	source, err := taskCompletionRecoverySource(bundle, c.Task, lineage)
	if err != nil {
		return c, err
	}
	c.SourceNode, c.SourceRun, c.ResultDigest = source.Node, source.Run, source.ResultDigest
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	c.CommandID = fmt.Sprintf("completion-recovery-%x", sha256.Sum256(raw))
	return c, nil
}

func taskCompletionRecoverySource(bundle GoalBundle, task TaskID, lineage TaskCompletionLineage) (TaskCompletionRun, error) {
	current := map[NodeID]bool{}
	for _, candidate := range bundle.Tasks {
		if candidate.ID != task || candidate.Graph.Development == nil {
			continue
		}
		for _, binding := range candidate.Graph.Development.Nodes {
			current[binding.ID] = !binding.Retired
		}
	}
	for _, run := range slices.Backward(lineage.Runs) {
		if !current[run.Node] {
			continue
		}
		delete(current, run.Node)
		if run.Class == "success" || run.ResultDigest == ([32]byte{}) {
			continue
		}
		if run.Stage != DevelopmentImplement {
			return run, ErrTaskCompletionStageUnsupported
		}
		return run, nil
	}
	return TaskCompletionRun{}, ErrNotFound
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
		b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
		if err != nil {
			return err
		}
		q.ExecutionGraph = g.Revision
		recovery, err := validateTaskCompletionRestart(ctx, tx, c, b, g)
		if err != nil {
			return err
		}
		out, err = applyTaskCompletionRecovery(ctx, tx, c, q, b, g, snapshot, recovery, digest)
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

func applyTaskCompletionRecovery(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, b GoalBundle, g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, recovery WorkRecoveryBinding, digest [32]byte) (TaskCompletionRecoveryReceipt, error) {
	if c.OwnerEvidence.ContinuationReady {
		resume := ResumeReceipt{Resumed: true, RunID: c.SourceRun}
		_, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: c.SourceRun})
		if errors.Is(err, ErrResumeDenied) {
			resume, err = taskCompletionPendingResume(ctx, tx, q, g)
		}
		if err == nil {
			return continueTaskCompletion(ctx, tx, c, q, b, g, resume)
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
	return out, settleProjections(ctx, tx, q)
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
