package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// This trusted intake executor publishes specification and configured target
// inputs. It cannot supply implementation, Gate, Review or integration evidence.
// Every development effect must still run through its owner executor.
func (s *developmentSession) executeSessionInput(ctx context.Context, q flow.ExecutionRequest, config DevelopmentTaskConfig, settlement *claimSettlement) (flow.SettleReceipt, error) {
	m, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		if ctx.Err() != nil {
			return s.parkSessionInput(ctx, q, settlement, "development_input")
		}
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	b, ok := config.Stages[flow.DevelopmentImplement]
	if !ok || config.Specification == "" || len(m.Node.Inputs) != 0 || len(m.Node.Outputs) != 3 || len(m.Node.Outcomes) != 1 {
		return s.rt.agents.settleAdmissionFailure(ctx, q, flow.ErrDevelopmentContract, settlement)
	}
	values := map[string]string{"specification": config.Specification, "workspace": b.Development.WorktreeRoot, "target": b.Development.IntegrationGitTarget.RepositoryRefKey}
	types := map[string]string{"specification": "flow.development.task_specification", "workspace": "flow.development.workspace_receipt", "target": "flow.development.integration_target"}
	c := agentResultCommand(q)
	c.Class, c.EffectState, c.Outcome = "success", "settled", m.Node.Outcomes[0]
	for _, p := range m.Node.Outputs {
		value, ok := values[p.Name]
		if !ok || p.Type != types[p.Name] || p.Version != 1 {
			return s.rt.agents.settleAdmissionFailure(ctx, q, flow.ErrDevelopmentContract, settlement)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return flow.SettleReceipt{}, err
		}
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: p.Name, Type: p.Type, Version: p.Version, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	return s.settleSessionInput(ctx, c, settlement)
}
