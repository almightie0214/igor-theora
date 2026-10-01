package bridge

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Only registered Investigation work gets source-Run observations. Normal
// Session work retains its existing task delta and conversation policy.
func (a *agentRuntime) bindInvestigationBriefing(ctx context.Context, q flow.ExecutionRequest, c *studio.LoopCommand) error {
	manifest, err := a.store.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return err
	}
	origin := manifest.Admission.Origin.WorkExecution
	if origin == nil || origin.Project != string(q.Project) || origin.Goal != string(q.Goal) || origin.Task != string(q.Task) || origin.WorkflowRun != q.WorkflowRun || origin.WorkUnit != string(q.WorkUnit) || origin.RunID != q.RunID || origin.Material == nil {
		return studio.ErrConflict
	}
	var unit flow.WorkUnit
	if err := json.Unmarshal(origin.Material.WorkUnit, &unit); err != nil {
		return err
	}
	if unit.Investigation != nil {
		c.BriefingPort = func(ctx context.Context) (json.RawMessage, error) {
			return a.investigationBriefing(ctx, q, manifest.ID)
		}
	}
	return nil
}

func (a *agentRuntime) investigationBriefing(ctx context.Context, q flow.ExecutionRequest, run studio.AgentRunID) (json.RawMessage, error) {
	material, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return nil, err
	}
	if material.WorkUnit.Investigation == nil {
		return nil, studio.ErrConflict
	}
	source := material.WorkUnit.Investigation.Source
	if source.Project != q.Project || source.Goal != q.Goal || source.Task != q.Task || source.Run == q.RunID || source.ResultDigest == ([32]byte{}) {
		return nil, studio.ErrConflict
	}
	detail, err := a.root.flow.QueryRunDetail(ctx, source.Project, source.Goal, source.Run)
	if err != nil {
		return nil, err
	}
	if detail.Run.Task != source.Task || detail.Run.WorkUnit != source.WorkUnit {
		return nil, studio.ErrConflict
	}
	sealed, loop, err := a.investigationStudioEvidence(ctx, source)
	if err != nil {
		return nil, err
	}
	flowRaw, err := json.Marshal(struct {
		ResultID, Class, Outcome, Reason, EffectState, RemainingWork string
		Operations                                                   []flow.OperationProtection
	}{detail.ResultID, detail.Class, detail.Outcome, detail.Reason, detail.EffectState, detail.RemainingWork, boundedSlice(detail.Operations, 16)})
	if err != nil {
		return nil, err
	}
	evidence, err := json.Marshal(struct {
		Source flow.InvestigationSource
		Flow   flow.ExecutionEvidenceReference
		Studio studio.ExecutionEvidenceReference
		Loop   *studio.ExecutionLoopObservation
	}{source, flow.ExecutionEvidenceReference{Owner: "flow", Kind: "source_run_result", Reference: "flow-run:" + source.Run + "/result", Digest: source.ResultDigest, Excerpt: boundedText(string(flowRaw), 4096), Available: true}, sealed, loop})
	if err != nil {
		return nil, err
	}
	return json.Marshal(studio.OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: q.RunID, AgentRun: run, Evidence: evidence})
}

func (a *agentRuntime) investigationStudioEvidence(ctx context.Context, source flow.InvestigationSource) (studio.ExecutionEvidenceReference, *studio.ExecutionLoopObservation, error) {
	owners, err := a.store.QueryExecutionRunOwners(ctx, string(source.Project), []string{source.Run})
	if err != nil {
		return studio.ExecutionEvidenceReference{}, nil, err
	}
	if len(owners) != 1 {
		return studio.ExecutionEvidenceReference{}, nil, studio.ErrConflict
	}
	owner := owners[0]
	if owner.Execution != source.Run || owner.Goal != string(source.Goal) || owner.Task != string(source.Task) || owner.WorkUnit != string(source.WorkUnit) {
		return studio.ExecutionEvidenceReference{}, nil, studio.ErrConflict
	}
	sealed, err := a.store.ExecutionSourceReference(ctx, owner)
	return sealed, owner.Loop, err
}
