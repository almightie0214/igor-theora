package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// The automatic executor authenticates provenance and assigns investigation.
// It does not certify Reviewer claims as facts or grant any new Tool authority.
func (s *developmentSession) executeSessionTriage(ctx context.Context, q flow.ExecutionRequest, _ DevelopmentTaskConfig, settlement *claimSettlement) (flow.SettleReceipt, error) {
	material, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	previous, err := s.rt.agents.store.NodeRunManifest(ctx, string(q.Project), material.Inputs["implementation"].Binding.ProducerRun)
	if err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	assignment, err := s.rt.root.flow.PrepareReviewCorrections(ctx, q, string(previous.ID))
	if err != nil {
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	raw, err := json.Marshal(assignment)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	c := agentResultCommand(q)
	c.Class, c.EffectState, c.Outcome = "success", "settled", "assigned"
	c.Outputs = []flow.ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
	for _, input := range q.Inputs {
		c.Outputs[0].Sources = append(c.Outputs[0].Sources, input.ID)
	}
	return s.settleSessionInput(ctx, c, settlement)
}

func (s *developmentSession) parkSessionInput(ctx context.Context, q flow.ExecutionRequest, settlement *claimSettlement, kind string) (flow.SettleReceipt, error) {
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.Checkpoint, _ = json.Marshal(struct{ Waiting string }{kind})
	c.RemainingWork = "operator input required; integration stages require fresh-round reentry"
	c.Reason = kind
	return s.settleSessionInput(ctx, c, settlement)
}

func (s *developmentSession) settleSessionInput(ctx context.Context, c flow.SettleCommand, settlement *claimSettlement) (flow.SettleReceipt, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return settlement.settle(persist, s.rt.root.flow, c)
}
