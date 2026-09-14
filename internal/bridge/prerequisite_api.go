package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *LocalAPIServer) prerequisiteRoutes(peer *LocalAPI) {
	owner := s.runtime.root.flow
	peer.routes["/internal/maestro/prerequisite/redesign"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.RedesignPrerequisiteCommand) (any, error) {
		return owner.RedesignPrerequisite(ctx, c)
	})}
	peer.routes["/internal/maestro/prerequisite/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) { return owner.QueryPrerequisites(ctx, q.Project) })}
	peer.routes["/internal/maestro/prerequisite/analysis"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.PrerequisiteRequest) (any, error) {
		return owner.RequestPrerequisiteAnalysis(ctx, c)
	})}
	peer.routes["/internal/maestro/prerequisite/apply"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.PrerequisiteCommand) (any, error) { return s.applyPrerequisite(ctx, c) })}
	peer.routes["/internal/maestro/prerequisite/release"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.PrerequisiteRequest) (any, error) {
		return owner.ReleasePrerequisite(ctx, c)
	})}
}

func (s *LocalAPIServer) applyPrerequisite(ctx context.Context, c flow.PrerequisiteCommand) (flow.PrerequisiteReceipt, error) {
	owner := s.runtime.root.flow
	prior, found, err := owner.PrerequisiteReceiptFor(ctx, c)
	if err != nil || found {
		return prior, err
	}
	if s.development == nil {
		return prior, studio.ErrUnavailable
	}
	items, err := owner.QueryPrerequisites(ctx, c.Project)
	if err != nil {
		return prior, err
	}
	for _, item := range items {
		if item.Source.Run != c.Source {
			continue
		}
		scope, err := s.development.taskProcessScope(ctx, item.Source.Goal, item.Source.Task)
		if err != nil {
			return prior, err
		}
		if scope.IntentDigest != item.Source.Intent || scope.Repair == nil || !scope.Repair.PrerequisiteRecovery {
			return prior, flow.ErrPrerequisite
		}
		if _, err = s.runtime.agents.store.ValidateTaskDelegation(ctx, string(c.Project), s.development.config.API.AuthorityRevision, scope); err != nil {
			return prior, err
		}
		if err = s.validatePrerequisiteSource(ctx, item.Source, scope); err != nil {
			return prior, err
		}
		return owner.ApplyPrerequisite(ctx, c)
	}
	return prior, flow.ErrNotFound
}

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
	return nil
}
