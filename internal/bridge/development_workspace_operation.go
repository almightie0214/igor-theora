package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) workspaceOperationCommand(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) (studio.WorkspaceOperationCommand, error) {
	var c studio.WorkspaceOperationCommand
	d := b.Development
	if d == nil || d.GitRepository != source.Operation.Key || d.Stage != source.Stage {
		return c, studio.ErrConflict
	}
	c = studio.WorkspaceOperationCommand{Origin: developmentOrigin(source.Request), Repository: d.GitRepository, Root: d.WorktreeRoot}
	request, err := studioClaimRequest(source.Request, source.Material)
	if err != nil {
		return c, err
	}
	m, err := a.store.WorkSession(ctx, request)
	if err == nil {
		w, err := a.store.WorkSessionWorkspace(ctx, m)
		c.Retained = &w
		return c, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return c, err
	}
	for _, run := range source.Request.ReplacedRuns {
		recovery, err := a.root.flow.WorkspaceRecovery(ctx, source.Request.Project, run)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return c, err
		}
		w, err := readConfirmedDevelopmentWorkspace(ctx, recovery, d)
		c.Retained = &w
		return c, err
	}
	return c, nil
}

func (a *agentRuntime) reconcileWorkspaceOperation(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) error {
	if b.Development == nil {
		return nil
	}
	c, err := a.workspaceOperationCommand(ctx, source, b)
	if err != nil {
		return err
	}
	observed, err := a.store.ObserveWorkspaceOperation(ctx, c)
	if err != nil {
		return err
	}
	if source.RunState == "suspended" && observed.AdmissionPresent {
		// An admitted owner needs its model evidence, not workspace-only recovery.
		return flow.ErrResumeDenied
	}
	if observed.State == studio.WorkspaceOperationIncomplete {
		err = a.withDevelopmentRecovery(ctx, source, func() error {
			var nativeErr error
			observed, nativeErr = studio.ReconcileWorkspaceOperation(ctx, c, observed.Digest, a.operationRecoveryLease(source, b, observed.Intent.Origin))
			return nativeErr
		})
		if err != nil {
			return err
		}
		observed, err = a.store.ObserveWorkspaceOperation(ctx, c)
		if err != nil {
			return err
		}
	}
	if observed.State != studio.WorkspaceOperationCompleted || observed.Receipt == nil {
		return nil
	}
	w := *observed.Receipt
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return a.root.flow.AcceptWorkspaceOperation(ctx, source, flow.WorkspaceOperationReceipt{Path: w.Path, Digest: sha256.Sum256(raw), NoModelAdmission: !observed.AdmissionPresent})
}

// This port binds a new owner action to its original operation, retained Flow
// resources and current Crew. A receipt digest is never substituted for it.
func (a *agentRuntime) operationRecoveryLease(source flow.ExecutionOperationSource, b AgentBinding, original studio.WorktreeOrigin) studio.WorktreeLeasePort {
	return studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != original {
			return studio.ErrConflict
		}
		wanted := flow.ExecutionResources{WritePaths: []string{path}, OperationKeys: []string{source.Operation.Key}}
		if err := a.root.flow.ValidateExecutionOperationRecovery(ctx, source, wanted); err != nil {
			return err
		}
		return a.validateOperationCrew(ctx, source, b)
	}}
}

func (a *agentRuntime) validateOperationCrew(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) error {
	current, err := a.root.crew.QueryCurrent(ctx, crew.ProjectKey(source.Request.Project))
	if err != nil {
		return err
	}
	role, assigned := crew.RoleID(source.Material.Work.Role), b.Crew.Agent
	if source.Material.Work.Agent != "" {
		assigned = crew.AgentID(source.Material.Work.Agent)
	}
	if role == "" {
		role = crew.RoleImplementer
	}
	request, err := crew.WorkRequest(current, role, assigned)
	if err != nil {
		// QueryCurrent validated the stored configuration. This pure selection
		// can reject a removed employee or changed Role without a store failure.
		return errors.Join(studio.ErrProcessAuthority, err)
	}
	snapshot, err := a.root.crew.Resolve(ctx, request)
	if err != nil {
		return err
	}
	if !snapshot.EffectiveTools().Allows("workspace.write") {
		return studio.ErrProcessAuthority
	}
	return nil
}

func (a *agentRuntime) replayWorkspaceOperation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.WorktreeReceipt, bool, error) {
	source, err := a.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "workspace")
	if errors.Is(err, sql.ErrNoRows) {
		return studio.WorktreeReceipt{}, false, nil
	}
	if err != nil {
		return studio.WorktreeReceipt{}, true, err
	}
	if source.Operation.State != "settled" {
		return studio.WorktreeReceipt{}, true, flow.ErrOperationReplayed
	}
	c, err := a.workspaceOperationCommand(ctx, source, b)
	if err != nil {
		return studio.WorktreeReceipt{}, true, err
	}
	observed, err := studio.ObserveWorkspaceOperation(ctx, c)
	if err != nil || observed.Receipt == nil {
		return studio.WorktreeReceipt{}, true, errors.Join(studio.ErrConflict, err)
	}
	w := *observed.Receipt
	return w, true, a.developmentLease(q, w.Origin).Validate(ctx, w.Origin, w.Path)
}
