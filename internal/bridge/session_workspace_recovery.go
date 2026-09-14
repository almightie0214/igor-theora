package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionWorkspaceRecoveryCommand struct {
	Project flow.ProjectKey
	Run     string
}

func (s *developmentSession) recoverWorkspace(ctx context.Context, c sessionWorkspaceRecoveryCommand) (string, error) {
	prior, err := s.rt.root.flow.WorkspaceRecovery(ctx, c.Project, c.Run)
	if err == nil {
		return prior.Path, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	source, err := s.rt.root.flow.ReadWorkspaceRecoverySource(ctx, c.Project, c.Run)
	if err != nil {
		return "", err
	}
	q := source.Request
	// Allocation recovery ends before model admission. Other failed Tool/model
	// effects must use their owner rather than this workspace-only confirmation.
	if _, err = s.rt.agents.store.NodeRunManifest(ctx, string(c.Project), c.Run); !errors.Is(err, sql.ErrNoRows) {
		return "", errors.Join(studio.ErrConflict, err)
	}
	configured, err := s.gateRecoveryTask(ctx, q)
	if err != nil {
		return "", err
	}
	b, ok := configured.Stages[flow.DevelopmentImplement]
	if !ok || b.Development == nil || b.Development.GitRepository != source.Repository {
		return "", studio.ErrConflict
	}
	w, err := s.restoreStoppedWorkspace(ctx, source, b.Development)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return "", err
	}
	err = s.rt.root.flow.ConfirmWorkspaceRecovery(ctx, flow.WorkspaceRecoveryReceipt{Source: source, Path: w.Path, Digest: sha256.Sum256(raw)})
	return w.Path, err
}

func (s *developmentSession) restoreStoppedWorkspace(ctx context.Context, source flow.WorkspaceRecoverySource, d *DevelopmentBinding) (studio.WorktreeReceipt, error) {
	if source.AllocationRun != "" {
		previous, err := s.rt.root.flow.WorkspaceRecovery(ctx, source.Request.Project, source.AllocationRun)
		if err != nil {
			return studio.WorktreeReceipt{}, err
		}
		w, err := readConfirmedDevelopmentWorkspace(ctx, previous, d)
		if err != nil {
			return w, err
		}
		if err = studio.ValidateWorktreeAllocation(ctx, w); err != nil {
			return w, err
		}
		return w, s.rt.root.flow.ValidateWorkspaceRecovery(ctx, source, w.Path)
	}
	intent, err := studio.ReadWorktreeIntent(ctx, source.Repository, d.WorktreeRoot, developmentOrigin(source.Request))
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	port := studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != intent.Origin || path != intent.Path {
			return studio.ErrConflict
		}
		return s.rt.root.flow.ValidateWorkspaceRecovery(ctx, source, path)
	}}
	return studio.RecoverWorktreeAllocation(ctx, intent, port)
}

func (a *agentRuntime) recoveredDevelopmentWorkspace(ctx context.Context, q flow.ExecutionRequest, d *DevelopmentBinding) (studio.WorktreeReceipt, error) {
	recovery, err := a.root.flow.RecoveredWorkspace(ctx, q)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	w, err := readConfirmedDevelopmentWorkspace(ctx, recovery, d)
	if err != nil {
		return w, err
	}
	return w, a.developmentLease(q, w.Origin).Validate(ctx, w.Origin, w.Path)
}

func readConfirmedDevelopmentWorkspace(ctx context.Context, recovery flow.WorkspaceRecoveryReceipt, d *DevelopmentBinding) (studio.WorktreeReceipt, error) {
	w, err := studio.ReadWorktreeReceipt(ctx, recovery.Path)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	if sha256.Sum256(raw) != recovery.Digest || w.Origin != developmentOrigin(recovery.Source.Request) || w.GitRepository != d.GitRepository || filepath.Dir(filepath.Dir(w.Path)) != d.WorktreeRoot {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	return w, nil
}

func (a *agentRuntime) retainedImplementationWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.WorktreeReceipt, error) {
	if b.ImplementationPrevious != nil {
		return a.continuedImplementationWorkspace(ctx, q, b)
	}
	return a.recoveredDevelopmentWorkspace(ctx, q, b.Development)
}
