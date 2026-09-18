package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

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
	q := recovery.Source.Request
	if sha256.Sum256(raw) != recovery.Digest || w.GitRepository != d.GitRepository || filepath.Dir(filepath.Dir(w.Path)) != d.WorktreeRoot {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	if w.Origin.Project != string(q.Project) || w.Origin.Goal != string(q.Goal) || w.Origin.Task != string(q.Task) {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	if recovery.Source.Assignment == nil && recovery.Source.AllocationRun == "" && w.Origin != developmentOrigin(q) {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	return w, nil
}
