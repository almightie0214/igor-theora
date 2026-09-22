package bridge

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) bindContinuedTokenBudget(ctx context.Context, q flow.ExecutionRequest, b *AgentBinding, previous studio.RunManifest) error {
	b.Budget = claimBudget(q.ExecutionPolicy, previous.Admission.Budget)
	allowed, err := a.continuationRouteChangeAllowed(ctx, q, previous)
	if err != nil || !allowed {
		return err
	}
	current, err := a.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
	if err != nil {
		return err
	}
	b.Budget, err = a.continuationSupervisorBudget(ctx, previous, b.Budget, current)
	return err
}

// A replacement already has an admitted route. The older parked source does
// not authorize selecting again after an unrelated configuration publication.
func (a *agentRuntime) continuationRouteChangeAllowed(ctx context.Context, q flow.ExecutionRequest, previous studio.RunManifest) (bool, error) {
	origin := previous.Admission.Origin.NodeRun
	if q.ContinuationRun == "" || origin == nil || origin.RunID != q.ContinuationRun {
		return false, nil
	}
	source, err := a.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.ContinuationRun)
	return err == nil && source.Reason == "model_capability_options_unavailable", err
}

func (a *agentRuntime) continuationSupervisorBudget(ctx context.Context, previous studio.RunManifest, budget studio.BudgetSnapshot, current crew.ConfigRevision) (studio.BudgetSnapshot, error) {
	if budget.Allocation == nil {
		return budget, nil
	}
	var prior crew.SnapshotMaterial
	if err := json.Unmarshal(previous.Admission.Budget.Supervisor, &prior); err != nil {
		return budget, err
	}
	retained := crew.ConfigRevision{Registry: crew.Registry{Roles: []crew.Role{prior.Role}}}
	validation, err := a.store.ValidateRoleRoute(ctx, roleRouteCheck(retained, prior.Route))
	if err != nil || validation.Valid {
		return budget, err
	}
	snapshot, err := a.root.crew.Resolve(ctx, crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest, Agent: prior.Agent.ID, Tools: prior.Tools})
	if err != nil {
		return budget, err
	}
	budget.Supervisor, err = json.Marshal(snapshot.Material())
	if err != nil {
		return budget, err
	}
	if err = a.store.ValidateWorkContinuationBudget(ctx, string(current.Project), previous.ID, budget); err != nil {
		return budget, err
	}
	validation, err = a.store.ValidateRoleRoute(ctx, roleRouteCheck(current, snapshot.Material().Route))
	if err == nil && !validation.Valid {
		err = studio.ErrUnavailable
	}
	return budget, err
}
