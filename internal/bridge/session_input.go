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
func (s *developmentSession) executeSessionInput(ctx context.Context, q flow.ExecutionRequest, config DevelopmentTaskConfig) (flow.SettleCommand, error) {
	m, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		if ctx.Err() != nil {
			return s.parkSessionInput(q, "development_input")
		}
		return s.rt.agents.admissionFailureCommand(q, err)
	}
	b, ok := config.Stages[flow.DevelopmentImplement]
	if !ok || config.Specification == "" || len(m.WorkUnit.Inputs) != 0 || len(m.WorkUnit.Outputs) != 3 || len(m.WorkUnit.Outcomes) != 1 {
		return s.rt.agents.admissionFailureCommand(q, flow.ErrDevelopmentContract)
	}
	values := map[string]string{"specification": config.Specification, "workspace": b.Development.WorktreeRoot, "target": b.Development.IntegrationGitTarget.RepositoryRefKey}
	types := map[string]string{"specification": "flow.development.task_specification", "workspace": "flow.development.workspace_receipt", "target": "flow.development.integration_target"}
	c := agentResultCommand(q)
	c.Class, c.EffectState, c.Outcome = "success", "settled", m.WorkUnit.Outcomes[0]
	for _, p := range m.WorkUnit.Outputs {
		value, ok := values[p.Name]
		if !ok || p.Type != types[p.Name] {
			return s.rt.agents.admissionFailureCommand(q, flow.ErrDevelopmentContract)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return flow.SettleCommand{}, err
		}
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: p.Name, Type: p.Type, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	return c, nil
}
