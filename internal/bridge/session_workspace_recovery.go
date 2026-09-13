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
	if !ok || b.Development == nil || b.Development.Repository != source.Repository {
		return "", studio.ErrConflict
	}
	intent, err := studio.ReadWorktreeIntent(ctx, source.Repository, b.Development.WorktreeRoot, developmentOrigin(q))
	if err != nil {
		return "", err
	}
	port := studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != intent.Origin || path != intent.Path {
			return studio.ErrConflict
		}
		return s.rt.root.flow.ValidateWorkspaceRecovery(ctx, source, path)
	}}
	w, err := studio.RecoverWorktreeAllocation(ctx, intent, port)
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

func (a *agentRuntime) recoveredDevelopmentWorkspace(ctx context.Context, q flow.ExecutionRequest, d *DevelopmentBinding) (studio.WorktreeReceipt, error) {
	recovery, err := a.root.flow.RecoveredWorkspace(ctx, q)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	w, err := studio.ReadWorktreeReceipt(ctx, recovery.Path)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	if sha256.Sum256(raw) != recovery.Digest || w.Origin != developmentOrigin(recovery.Source.Request) || w.Repository != d.Repository || filepath.Dir(filepath.Dir(w.Path)) != d.WorktreeRoot {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	err = a.developmentLease(q, w.Origin).Validate(ctx, w.Origin, w.Path)
	return w, err
}

func (a *agentRuntime) retainedImplementationWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.WorktreeReceipt, error) {
	if b.ImplementationPrevious != nil {
		return a.continuedImplementationWorkspace(ctx, q, b)
	}
	return a.recoveredDevelopmentWorkspace(ctx, q, b.Development)
}
