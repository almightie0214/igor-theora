package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *LocalAPIServer) validatePrerequisiteSource(ctx context.Context, n flow.PrerequisiteSource, scope studio.ProcessDelegationScope) error {
	policy, err := s.runtime.root.flow.QueryExecutionPolicy(ctx, s.handler.flowCaller(), n.Project, 0)
	if err != nil {
		return err
	}
	if policy.AuthorityRevision != s.development.config.API.AuthorityRevision {
		return flow.ErrPrerequisite
	}
	proof, err := s.runtime.agents.store.InspectRepairSource(ctx, string(n.Project), n.Run, claimBudget(policy, studio.BudgetSnapshot{}))
	if err != nil {
		return err
	}
	if !proof.EffectsSettled || !proof.BudgetAvailable {
		return flow.ErrPrerequisite
	}
	actions, err := s.currentRepairActions(ctx, proof.Manifest, []flow.ConflictRepairAction{flow.ConflictOriginalImplementer})
	if err != nil {
		return err
	}
	if len(actions) != 1 {
		return flow.ErrPrerequisite
	}
	workspace, err := s.runtime.agents.store.WorkSessionWorkspace(ctx, proof.Manifest)
	if err != nil {
		return err
	}
	if workspace.GitRepository != scope.GitRepository {
		return flow.ErrPrerequisite
	}
	if n.Report.WorkspaceDigest != ([32]byte{}) {
		current, err := studio.ObserveWorktreeContentIdentity(ctx, workspace)
		if err != nil {
			return err
		}
		if current != n.Report.WorkspaceDigest {
			return flow.ErrPrerequisite
		}
	}
	return nil
}
