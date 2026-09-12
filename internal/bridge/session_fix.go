package bridge

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) bindFix(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	assignment, err := s.rt.root.flow.ReadFixAssignment(ctx, q)
	if err != nil {
		return b, err
	}
	source, err := s.rt.agents.store.NodeRunManifest(ctx, string(q.Project), assignment.Lineage.PreviousNodeRun)
	if err != nil {
		return b, err
	}
	if string(source.ID) != assignment.Lineage.PreviousRun {
		return b, studio.ErrConflict
	}
	m, err := s.workSession(ctx, q)
	if err != nil {
		return b, err
	}
	b.FixPreviousLane = &source.Admission.Lane
	return s.bindWorkSession(ctx, q, b, m)
}

func (s *developmentSession) workSession(ctx context.Context, q flow.ExecutionRequest) (studio.RunManifest, error) {
	material, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	var request studio.NodeRunRequest
	if err = json.Unmarshal(raw, &request); err != nil {
		return studio.RunManifest{}, err
	}
	raw, err = json.Marshal(material)
	if err != nil {
		return studio.RunManifest{}, err
	}
	request.Material = &studio.TaskMaterial{}
	if err = json.Unmarshal(raw, request.Material); err != nil {
		return studio.RunManifest{}, err
	}
	return s.rt.agents.store.WorkSession(ctx, request)
}

func (s *developmentSession) bindWorkSession(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m studio.RunManifest) (AgentBinding, error) {
	w, err := s.rt.agents.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return b, err
	}
	if w.Repository != b.Development.Repository {
		return b, studio.ErrConflict
	}
	if err = s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{w.Path, m.Admission.Execution.Scratch}, EffectKeys: []string{w.Repository}}); err != nil {
		return b, err
	}
	b.Crew, err = s.rt.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return b, err
	}
	b.Development.Workspace = &w
	b.Execution = m.Admission.Execution
	return b, nil
}

func (s *developmentSession) claimScratch(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	path, err := studio.AllocateScratch(ctx, b.Execution.Scratch, q.RunID, func(ctx context.Context, path string) error {
		return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	})
	if err != nil {
		return b, err
	}
	b.Execution.Scratch = path
	return b, nil
}
