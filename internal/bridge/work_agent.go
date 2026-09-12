package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func (a *agentRuntime) assignedCrew(ctx context.Context, q flow.ExecutionRequest, request crew.ResolveRequest) (crew.CrewSnapshot, error) {
	snapshot, err := a.root.crew.Resolve(ctx, request)
	if err != nil {
		return snapshot, err
	}
	m := snapshot.Material()
	assigned, err := a.root.flow.AssignWorkAgent(ctx, q, flow.WorkAgent{Agent: string(m.Agent.ID), Role: string(m.Role.ID)})
	if err != nil {
		return crew.CrewSnapshot{}, err
	}
	if assigned.Agent == string(m.Agent.ID) {
		return snapshot, nil
	}
	request.Agent = crew.AgentID(assigned.Agent)
	return a.root.crew.Resolve(ctx, request)
}
