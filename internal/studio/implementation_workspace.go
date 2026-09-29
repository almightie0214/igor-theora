package studio

import (
	"context"
	"path/filepath"
)

// OpenImplementationWorkspace executes the Studio plan under a current Flow
// reservation. Retained work precedes fresh allocation and never observes a new
// integration head. A recovered allocation has already been confirmed by Flow.
func (s *Store) OpenImplementationWorkspace(ctx context.Context, c WorkWorkspaceCommand, target IntegrationGitTarget, recovered *WorktreeReceipt, authorize func(context.Context, []string) error) (WorktreeReceipt, error) {
	p, err := s.PlanWorkWorkspace(ctx, c)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if p.Session != nil {
		if p.Workspace == nil || p.Session.Admission.Fix != nil || p.Session.Admission.Review != nil {
			return WorktreeReceipt{}, ErrConflict
		}
		return *p.Workspace, s.ValidateWorkWorkspace(ctx, p, authorize)
	}
	if recovered != nil {
		q, o := c.Request, recovered.Origin
		if o.Project != q.Project || o.Goal != q.Goal || o.Task != q.Task || o.WorkUnit != q.WorkUnit || recovered.GitRepository != c.GitRepository {
			return WorktreeReceipt{}, ErrConflict
		}
		p.Workspace, p.WritePaths = recovered, []string{filepath.Dir(recovered.Path)}
		return *recovered, s.ValidateWorkWorkspace(ctx, p, authorize)
	}
	if authorize == nil {
		return WorktreeReceipt{}, ErrConflict
	}
	if err = authorize(ctx, []string{c.WorktreeRoot}); err != nil {
		return WorktreeReceipt{}, err
	}
	base, err := PrepareImplementationHead(ctx, c.GitRepository, target)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	q := c.Request
	origin := WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	lease := WorktreeLeasePort{Validate: func(ctx context.Context, actual WorktreeOrigin, path string) error {
		if actual != origin {
			return ErrConflict
		}
		return authorize(ctx, []string{filepath.Dir(path)})
	}}
	return AllocateWorktree(ctx, WorktreeCommand{Origin: origin, GitRepository: c.GitRepository, Root: c.WorktreeRoot, BaseCommit: base}, lease)
}
