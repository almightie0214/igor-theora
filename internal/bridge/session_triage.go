package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The automatic executor authenticates implementation provenance and asks Flow
// for the sealed fix assignment. It interprets neither Review nor conflict
// workflow semantics and grants no new Tool authority.
func (s *developmentSession) executeSessionTriage(ctx context.Context, q flow.ExecutionRequest, _ DevelopmentTaskConfig, settlement *claimSettlement) (flow.SettleReceipt, error) {
	material, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	var reference studio.ImplementationReference
	if err = json.Unmarshal(material.Inputs["implementation"].Payload, &reference); err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	repository, ok := s.developmentRepository(q.Goal, q.Task)
	if !ok {
		return s.rt.agents.settleAdmissionFailure(ctx, q, studio.ErrConflict, settlement)
	}
	implementation, err := studio.ReadImplementation(ctx, repository, reference)
	if err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	previous, err := s.rt.agents.store.NodeRunManifest(ctx, string(q.Project), implementation.Provenance.RunID)
	if err != nil || previous.ID != implementation.Provenance.SourceAgentRun {
		return s.rt.agents.settleAdmissionFailure(ctx, q, studio.ErrConflict, settlement)
	}
	assignment, err := s.rt.root.flow.PrepareFixAssignment(ctx, q, string(previous.ID), implementation.Provenance.RunID)
	if err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	raw, err := json.Marshal(assignment)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	c := agentResultCommand(q)
	c.Class, c.EffectState, c.Outcome = "success", "settled", "assigned"
	c.Outputs = []flow.ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Payload: raw, Digest: sha256.Sum256(raw)}}
	for _, input := range q.Inputs {
		c.Outputs[0].Sources = append(c.Outputs[0].Sources, input.ID)
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return settlement.settleDevelopment(persist, s.rt.root.flow, q, c, q.Node)
}

func (s *developmentSession) parkSessionInput(ctx context.Context, q flow.ExecutionRequest, settlement *claimSettlement, kind string) (flow.SettleReceipt, error) {
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.Checkpoint, _ = json.Marshal(struct{ Waiting string }{kind})
	c.RemainingWork = "operator input required; integration stages require a fresh operational attempt in the same semantic round"
	c.Reason = kind
	return s.settleSessionInput(ctx, c, settlement)
}

func (s *developmentSession) settleSessionInput(ctx context.Context, c flow.SettleCommand, settlement *claimSettlement) (flow.SettleReceipt, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return settlement.settle(persist, s.rt.root.flow, c)
}
