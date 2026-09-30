package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The automatic executor authenticates implementation provenance and asks Flow
// for the sealed fix assignment. It interprets neither Review nor conflict
// workflow semantics and grants no new Tool authority.
func (s *developmentSession) executeSessionTriage(ctx context.Context, q flow.ExecutionRequest, _ DevelopmentTaskConfig) (flow.SettleCommand, error) {
	material, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return s.rt.agents.admissionFailureCommand(q, err)
	}
	var reference studio.ImplementationReference
	if err = json.Unmarshal(material.Inputs["implementation"].Payload, &reference); err != nil {
		return s.rt.agents.admissionFailureCommand(q, err)
	}
	repository, ok := s.developmentRepository(q.Goal, q.Task)
	if !ok {
		return s.rt.agents.admissionFailureCommand(q, studio.ErrConflict)
	}
	implementation, err := studio.ReadImplementation(ctx, repository, reference)
	if err != nil {
		return s.rt.agents.admissionFailureCommand(q, err)
	}
	previous, err := s.rt.agents.store.WorkExecutionManifest(ctx, string(q.Project), implementation.Provenance.RunID)
	if err != nil || previous.ID != implementation.Provenance.SourceAgentRun {
		return s.rt.agents.admissionFailureCommand(q, studio.ErrConflict)
	}
	assignment, err := s.rt.root.flow.PrepareFixAssignment(ctx, q, string(previous.ID), implementation.Provenance.RunID)
	if err != nil {
		return s.rt.agents.admissionFailureCommand(q, err)
	}
	raw, err := json.Marshal(assignment)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	c := agentResultCommand(q)
	c.Class, c.EffectState, c.Outcome = "success", "settled", "assigned"
	c.Outputs = []flow.ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Payload: raw, Digest: sha256.Sum256(raw)}}
	for _, input := range q.Inputs {
		c.Outputs[0].Sources = append(c.Outputs[0].Sources, input.ID)
	}
	return c, nil
}

func (s *developmentSession) parkSessionInput(q flow.ExecutionRequest, kind string) (flow.SettleCommand, error) {
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.Checkpoint, _ = json.Marshal(struct{ Waiting string }{kind})
	c.RemainingWork = "operator input required; integration stages require a fresh operational attempt in the same semantic round"
	c.Reason = kind
	return c, nil
}
