package bridge

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Conflict authority comes from the sealed Flow command, never a Review-shaped
// copy of its proposal. Existing work-session and resource owners retain fences.
func (s *developmentSession) bindConflictFix(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	material, err := s.rt.root.flow.ReadConflictRepair(ctx, q)
	if err != nil {
		return b, err
	}
	assignment := material.Command.Assignment
	source, err := s.rt.agents.store.NodeRunManifest(ctx, string(q.Project), assignment.Lineage.PreviousNodeRun)
	if err != nil {
		return b, err
	}
	if string(source.ID) != assignment.Lineage.PreviousRun {
		return b, studio.ErrConflict
	}
	b.FixPreviousLane = &source.Admission.Lane
	m, err := s.workSession(ctx, q)
	if err == nil {
		b, err = s.bindWorkSession(ctx, q, b, m)
		if err == nil {
			b.RepairWorkspace = b.Development.Workspace
		}
		return b, err
	}
	if !errors.Is(err, sql.ErrNoRows) || assignment.Mode != flow.IsolatedFixer {
		return b, err
	}
	return s.claimScratch(ctx, q, b)
}

func (a *agentRuntime) conflictDevelopmentWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (studio.WorktreeReceipt, error) {
	material, err := a.root.flow.ReadConflictRepair(ctx, q)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	if b.FixPreviousLane == nil {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	request, err := studioClaimRequest(q, m)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	var implementation studio.AgentRunID
	if material.Command.Assignment.Mode == flow.OriginalImplementerResume {
		implementation = studio.AgentRunID(material.Command.Assignment.Lineage.PreviousRun)
	}
	workspace, err := a.store.ResolveFixWorkspace(ctx, request, *b.FixPreviousLane, implementation, b.Development.Workspace)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	if workspace != nil {
		return *workspace, nil
	}
	if material.Command.Assignment.Mode != flow.IsolatedFixer {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	var ref studio.ImplementationReference
	if err := developmentInput(m, "implementation", &ref); err != nil {
		return studio.WorktreeReceipt{}, err
	}
	previous, err := studio.ReadImplementation(ctx, b.Development.GitRepository, ref)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	origin := developmentOrigin(q)
	return studio.AllocateWorktree(ctx, studio.WorktreeCommand{Origin: origin, GitRepository: b.Development.GitRepository, Root: b.Development.WorktreeRoot, BaseCommit: previous.Commit}, a.developmentLease(q, origin))
}
