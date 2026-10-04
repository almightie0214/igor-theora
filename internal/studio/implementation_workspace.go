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
	return s.allocateImplementationWorkspace(ctx, c, target, authorize)
}

func (s *Store) allocateImplementationWorkspace(ctx context.Context, c WorkWorkspaceCommand, target IntegrationGitTarget, authorize func(context.Context, []string) error) (WorktreeReceipt, error) {
	if authorize == nil {
		return WorktreeReceipt{}, ErrConflict
	}
	if err := authorize(ctx, []string{c.WorktreeRoot}); err != nil {
		return WorktreeReceipt{}, err
	}
	q := c.Request
	origin := WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	base, err := s.implementationWorkspaceBase(ctx, c, target, origin, authorize)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	lease := WorktreeLeasePort{Validate: func(ctx context.Context, actual WorktreeOrigin, path string) error {
		if actual != origin {
			return ErrConflict
		}
		return authorize(ctx, []string{filepath.Dir(path)})
	}}
	workspace, err := AllocateWorktree(ctx, WorktreeCommand{Origin: origin, GitRepository: c.GitRepository, Root: c.WorktreeRoot, BaseCommit: base}, lease)
	if err == nil && q.PreservedSource != nil {
		_, err = s.PreparePreservedSourceWorkspace(ctx, PreservedSourceWorkspaceCommand{Project: q.Project, Workflow: q.WorkflowRun, ContextKey: q.ContextKey, Command: "source-workspace-" + q.RunID, Binding: *q.PreservedSource, Worktree: workspace}, lease)
	}
	return workspace, err
}

func (s *Store) implementationWorkspaceBase(ctx context.Context, c WorkWorkspaceCommand, target IntegrationGitTarget, origin WorktreeOrigin, authorize func(context.Context, []string) error) (string, error) {
	q := c.Request
	if q.PreservedSource != nil {
		source, err := s.PreparePreservedSourceGitBase(ctx, PreservedSourceGitBaseCommand{Project: q.Project, Workflow: q.WorkflowRun, Command: "source-base-" + q.RunID, Binding: *q.PreservedSource, Worktree: WorktreeCommand{Origin: origin, GitRepository: c.GitRepository, Root: c.WorktreeRoot}}, authorize)
		return source.Head, err
	}
	if q.StartCommit != "" {
		if commit, err := ResolveWorkflowStartCommit(ctx, c.GitRepository, q.StartCommit); err == nil {
			return commit, nil
		}
		// Initial Start may name target objects not imported into the source yet.
		// Reuse the ordinary authorized import, then resolve only the frozen OID.
		if _, err := PrepareImplementationHead(ctx, c.GitRepository, target); err != nil {
			return "", err
		}
		return ResolveWorkflowStartCommit(ctx, c.GitRepository, q.StartCommit)
	}
	return PrepareImplementationHead(ctx, c.GitRepository, target)
}
