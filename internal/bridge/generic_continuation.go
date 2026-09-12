package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) continueAgentWork(ctx context.Context, q flow.ExecutionRequest, request studio.NodeRunRequest) (studio.RunManifest, bool, error) {
	if _, fix := request.Material.Inputs["assignment"]; fix {
		return studio.RunManifest{}, false, nil
	}
	if q.ContinuationRun == "" && len(q.ReplacedRuns) == 0 {
		return studio.RunManifest{}, false, nil
	}
	previous, err := a.store.WorkSession(ctx, request)
	if errors.Is(err, sql.ErrNoRows) && q.ContinuationRun == "" {
		return studio.RunManifest{}, false, nil
	}
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	prior := previous.Admission
	paths := []string{prior.Execution.Workspace}
	if prior.Execution.Scratch != "" {
		paths = append(paths, prior.Execution.Scratch)
	}
	if err = a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: paths}); err != nil {
		return studio.RunManifest{}, true, err
	}
	crewRequest, err := a.root.crew.RestoreRequest(ctx, prior.Crew, prior.CrewDigest)
	if err != nil {
		return studio.RunManifest{}, true, err
	}
	snapshot, err := a.assignedCrew(ctx, q, crewRequest)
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
