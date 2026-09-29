package bridge

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) continueAgentWork(ctx context.Context, q flow.ExecutionRequest, binding AgentBinding, request studio.NodeRunRequest) (studio.RunManifest, bool, error) {
	if _, fix := request.Material.Inputs["assignment"]; fix {
		return studio.RunManifest{}, false, nil
	}
	if err := a.store.PrepareWaitingWorkContinuation(ctx, request); err != nil {
		return studio.RunManifest{}, true, err
	}
	plan, err := a.store.PlanWorkWorkspace(ctx, studio.WorkWorkspaceCommand{Request: request})
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	if plan.Session == nil {
		return studio.RunManifest{}, false, nil
	}
	prior := plan.Session.Admission
	if err = a.validateWorkWorkspace(ctx, q, plan); err != nil {
		return studio.RunManifest{}, true, err
	}
	binding, err = a.prepareWorkCrew(ctx, q, binding)
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	snapshot, err := a.assignedCrew(ctx, q, binding.Crew)
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	raw, err := json.Marshal(snapshot.Material())
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	captured, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	m, err := a.store.AdmitWorkContinuation(ctx, studio.AdmissionCommand{Lane: prior.Lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &request}, Crew: captured, Execution: prior.Execution, ContextView: prior.ContextView, Budget: claimBudget(q.ExecutionPolicy, prior.Budget)})
	return m, true, err
}
