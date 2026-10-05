package bridge

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) taskProcessScope(ctx context.Context, goal flow.GoalID, task flow.TaskID, work flow.WorkID) (studio.ProcessDelegationScope, error) {
	bundle, err := s.rt.root.flow.QueryBundle(ctx, s.config.API.Project, goal, 0)
	if err != nil {
		return studio.ProcessDelegationScope{}, err
	}
	for _, t := range bundle.Tasks {
		if t.ID != task {
			continue
		}
		config, ok, err := s.delegationTaskConfig(ctx, bundle, t)
		if err != nil {
			return studio.ProcessDelegationScope{}, err
		}
		if !ok {
			return studio.ProcessDelegationScope{}, studio.ErrConflict
		}
		b := mainIntegrationBinding(config.Stages[flow.DevelopmentImplement], flow.WorkUsesMainIntegration(t.Workflow, work))
		if b.Development == nil {
			return studio.ProcessDelegationScope{}, studio.ErrConflict
		}
		intent := flow.TaskIntentDigest(bundle, t)
		kinds := []string{"gate"}
		if b.ProcessTools || config.Stages[flow.DevelopmentFix].ProcessTools {
			kinds = append(kinds, "process")
		}
		d := b.Development
		return studio.ProcessDelegationScope{Repair: delegationRepairPolicy(t.Workflow), Goal: string(goal), Task: string(task), IntentDigest: intent, GitRepository: d.GitRepository, WorktreeRoot: d.WorktreeRoot, ScratchRoot: b.Execution.Scratch, GoExecutable: config.GoExecutable, IntegrationGitTarget: d.IntegrationGitTarget, Kinds: kinds}, nil
	}
	return studio.ProcessDelegationScope{}, sql.ErrNoRows
}

func delegationRepairPolicy(g flow.WorkflowSpecification) *studio.DelegatedRepairPolicy {
	if g.Development == nil || g.Development.ConflictRepair == nil {
		return nil
	}
	p := g.Development.ConflictRepair
	out := &studio.DelegatedRepairPolicy{PrerequisiteRecovery: p.PrerequisiteRecovery, PolicyReference: p.PolicyReference, ScopeReference: p.ScopeReference, AuthorityReference: p.AuthorityReference, BudgetReference: p.BudgetReference}
	for _, action := range p.Allowed {
		out.Allowed = append(out.Allowed, string(action))
	}
	return out
}

func (s *developmentSession) delegatedApproval(ctx context.Context, q flow.ExecutionRequest, req crew.ResolveRequest, kind string, execution studio.ExecutionScope, gate *studio.StructuralGateCommand) (studio.ProcessApproval, studio.ProcessDelegation, error) {
	scope, err := s.taskProcessScope(ctx, q.Goal, q.Task, q.WorkUnit)
	if err != nil {
		return studio.ProcessApproval{}, studio.ProcessDelegation{}, err
	}
	var snapshot crew.CrewSnapshot
	if kind == "process" {
		snapshot, err = s.rt.agents.assignedCrew(ctx, q, req)
	} else {
		snapshot, err = s.rt.root.crew.Resolve(ctx, req)
	}
	if err != nil {
		return studio.ProcessApproval{}, studio.ProcessDelegation{}, err
	}
	raw, err := json.Marshal(snapshot.Material())
	if err != nil {
		return studio.ProcessApproval{}, studio.ProcessDelegation{}, err
	}
	material, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
	if err != nil {
		return studio.ProcessApproval{}, studio.ProcessDelegation{}, err
	}
	use := studio.DelegatedProcessRequest{Project: string(q.Project), Command: kind + "-" + q.RunID, PolicyRevision: s.config.API.AuthorityRevision, Kind: kind, Run: q.RunID, Scope: scope, Execution: execution, Crew: material, Gate: gate}
	if err = s.validateProcessResources(ctx, q, scope.GitRepository, kind, execution); err != nil {
		return studio.ProcessApproval{}, studio.ProcessDelegation{}, err
	}
	caller := studio.ProcessCaller{Project: string(q.Project), Principal: s.config.API.Principal, PolicyRevision: s.config.API.AuthorityRevision, Operator: true}
	if _, err = s.rt.agents.store.DevelopmentAccess(ctx, caller, scope); err != nil {
		return studio.ProcessApproval{}, studio.ProcessDelegation{}, err
	}
	approval, err := s.rt.agents.store.AuthorizeDelegatedProcess(ctx, use, func(ctx context.Context) error {
		return s.validateProcessResources(ctx, q, scope.GitRepository, kind, execution)
	})
	var d studio.ProcessDelegation
	if err == nil {
		d, err = s.rt.agents.store.ProcessDelegationByID(ctx, string(q.Project), approval.Payload.DelegationID)
	}
	return approval, d, err
}

// The operator ceiling uses configured existing roots. Per-Task allocation is
// reserved and created later under Flow's claim; preview never creates paths.
func (s *developmentSession) delegationTaskConfig(ctx context.Context, bundle flow.GoalBundle, task flow.Task) (DevelopmentTaskConfig, bool, error) {
	for _, c := range s.config.Tasks {
		if c.Goal == bundle.ID && c.Task == task.ID {
			return c, true, nil
		}
	}
	p := s.config.API.Development
	if p == nil || task.Workflow.Development == nil || task.Workflow.Development.IntegrationGitTargetKey != p.IntegrationGitTarget.RepositoryRefKey {
		return DevelopmentTaskConfig{}, false, nil
	}
	project := crew.ProjectKey(bundle.Project)
	return DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, GoExecutable: p.GoExecutable, Stages: map[flow.DevelopmentStage]AgentBinding{
		flow.DevelopmentImplement: projectStageBinding(project, p, flow.DevelopmentImplement),
		flow.DevelopmentFix:       projectStageBinding(project, p, flow.DevelopmentFix),
	}}, true, nil
}

func (s *developmentSession) validateProcessResources(ctx context.Context, q flow.ExecutionRequest, repo, kind string, e studio.ExecutionScope) error {
	if _, err := s.rt.root.flow.ReadClaimMaterial(ctx, q); err != nil {
		return err
	}
	wanted := flow.ExecutionResources{WritePaths: []string{e.Workspace, e.Scratch}}
	if kind == "process" {
		wanted.OperationKeys = []string{repo}
	}
	return s.rt.root.flow.ValidateExecutionResources(ctx, q, wanted)
}
