package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) executeDevelopmentLoop(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, workspace studio.WorktreeReceipt, loop studio.LoopCommand) (studio.LoopResult, error) {
	result, err := a.executeCodex(ctx, q, loop)
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		err = errors.Join(err, a.preserveStoppedDevelopment(ctx, q, m, workspace))
	}
	return result, err
}

func (a *agentRuntime) preserveStoppedDevelopment(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, w studio.WorktreeReceipt) error {
	if w.Path == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	targets := []flow.ExecutionTarget{{Kind: flow.TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}, {Kind: flow.TargetGoal, Project: q.Project, Goal: q.Goal}, {Kind: flow.TargetProject, Project: q.Project}}
	observed, err := a.root.flow.QueryExecutionTargets(ctx, flow.ExecutionControlCaller{Project: q.Project, Principal: "studio-preservation", AuthorityRevision: "studio-preservation", Operator: true}, q.Project, targets)
	if err != nil {
		return err
	}
	for _, target := range observed.Targets {
		if !target.Hold.Active {
			continue
		}
		evidence, err := a.store.StoppedWorkspaceEvidence(ctx, m)
		if err != nil {
			return err
		}
		permit, err := a.root.flow.ReserveStoppedSnapshot(ctx, flow.StoppedSnapshotCommand{Request: q, CommandID: "snapshot-" + q.RunID, StopTarget: target.Target, StopGeneration: target.Hold.Generation, Path: filepath.Dir(w.Path), Repository: w.GitRepository, StoppedWriterEvidence: fmt.Sprintf("studio:%x", evidence)})
		if err != nil {
			return err
		}
		return a.preserveStoppedWorkspace(ctx, w, permit)
	}
	return nil
}

func (a *agentRuntime) preserveDevelopmentHandoff(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, w studio.WorktreeReceipt) error {
	if w.Path == "" {
		return nil
	}
	if _, err := a.store.StoppedWorkspaceEvidence(ctx, m); err != nil {
		return err
	}
	return a.withDevelopmentEffect(ctx, q, checkpointOperationKey(w.GitRepository, q.WorkflowRun, q.ContextKey), "handoff-snapshot", func() (bool, error) {
		_, err := studio.PreserveWorkflowWork(ctx, w, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID, a.developmentLease(q, w.Origin))
		return err == nil, err
	})
}

func (a *agentRuntime) preserveStoppedWorkspace(ctx context.Context, w studio.WorktreeReceipt, permit flow.StoppedSnapshotPermit) error {
	lease := studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		relative, err := filepath.Rel(filepath.Dir(w.Path), path)
		if origin != w.Origin || err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return studio.ErrConflict
		}
		return a.root.flow.ValidateStoppedSnapshot(ctx, permit)
	}}
	q := permit.Command.Request
	preserved, preserveErr := studio.PreserveWorkflowWork(ctx, w, q.WorkflowRun, q.ContextKey, permit.Command.CommandID, lease)
	var digest [32]byte
	if preserveErr == nil {
		raw, err := json.Marshal(preserved)
		if err != nil {
			preserveErr = err
		} else {
			digest = sha256.Sum256(raw)
		}
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return errors.Join(preserveErr, a.root.flow.SettleStoppedSnapshot(settleCtx, permit, digest))
}

func (a *agentRuntime) reconcileStoppedSnapshot(ctx context.Context, project flow.ProjectKey, pending flow.PendingExecutionOperation) error {
	permit, err := a.root.flow.ReadStoppedSnapshotPermit(ctx, project, pending.RunID, pending.Operation.ID)
	if err != nil {
		return err
	}
	q := permit.Command.Request
	m, err := a.store.WorkExecutionManifest(ctx, string(project), q.RunID)
	if err != nil {
		return err
	}
	_, preserved, err := studio.RetainedWorkflowWorkspace(ctx, m.Admission.Execution.Workspace, q.WorkflowRun, q.ContextKey, permit.Command.CommandID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(preserved)
	if err != nil {
		return err
	}
	return a.root.flow.SettleStoppedSnapshot(ctx, permit, sha256.Sum256(raw))
}

func (a *agentRuntime) reconcileHandoffSnapshot(ctx context.Context, source flow.ExecutionOperationSource) error {
	q := source.Request
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID)
	if err != nil {
		return err
	}
	_, preserved, err := studio.RetainedWorkflowWorkspace(ctx, m.Admission.Execution.Workspace, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(preserved)
	if err != nil {
		return err
	}
	return a.confirmOwnerOperation(ctx, source, sha256.Sum256(raw))
}
