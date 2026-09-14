package bridge

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) assignedCrew(ctx context.Context, q flow.ExecutionRequest, request crew.ResolveRequest) (crew.CrewSnapshot, error) {
	work, err := a.root.flow.QueryWorkRequirement(ctx, q)
	if err != nil {
		return crew.CrewSnapshot{}, err
	}
	if work.Assignment != nil {
		request.Agent = crew.AgentID(work.Assignment.Agent)
	}
	snapshot, err := a.root.crew.Resolve(ctx, request)
	if err != nil {
		return snapshot, err
	}
	m := snapshot.Material()
	if work.Work.Role != "" && string(m.Role.ID) != work.Work.Role {
		return crew.CrewSnapshot{}, fmt.Errorf("Crew Role does not match Flow work requirement")
	}
	if work.Work.Output != "" && string(m.Role.Output) != work.Work.Output {
		return crew.CrewSnapshot{}, fmt.Errorf("Crew output does not match Flow work requirement")
	}
	if work.Assignment != nil && string(m.Role.ID) != work.Assignment.Role {
		return crew.CrewSnapshot{}, fmt.Errorf("Crew Role does not match recorded work assignment")
	}
	assigned, err := a.root.flow.AssignWorkAgent(ctx, q, flow.WorkAgent{Agent: string(m.Agent.ID), Role: string(m.Role.ID)})
	if err != nil {
		return crew.CrewSnapshot{}, err
	}
	if assigned == (flow.WorkAgent{Agent: string(m.Agent.ID), Role: string(m.Role.ID)}) {
		return snapshot, nil
	}
	request.Agent = crew.AgentID(assigned.Agent)
	snapshot, err = a.root.crew.Resolve(ctx, request)
	if err != nil {
		return snapshot, err
	}
	m = snapshot.Material()
	if string(m.Agent.ID) != assigned.Agent || string(m.Role.ID) != assigned.Role {
		return crew.CrewSnapshot{}, fmt.Errorf("Crew identity does not match recorded work assignment")
	}
	return snapshot, nil
}

// Resolve fresh bindings only after retained admission/continuation lookup.
// A supplied exact revision remains frozen; Project bindings start unselected.
func (a *agentRuntime) prepareWorkCrew(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	work, err := a.root.flow.QueryWorkRequirement(ctx, q)
	if err != nil {
		return b, err
	}
	var current crew.ConfigRevision
	if b.Crew.Revision == 0 {
		current, err = a.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
	} else {
		current, err = a.root.crew.Query(ctx, crew.ProjectKey(q.Project), b.Crew.Revision)
		if err == nil && current.Digest != b.Crew.ConfigDigest {
			return b, crew.ErrRevisionConflict
		}
	}
	if err != nil {
		return b, err
	}
	b.Crew.Project, b.Crew.Revision, b.Crew.ConfigDigest = current.Project, current.Revision, current.Digest
	if work.Assignment != nil {
		b.Crew.Agent = crew.AgentID(work.Assignment.Agent)
	}
	if b.AutoCrew {
		b.Crew, err = crew.WorkRequest(current, crew.RoleID(work.Work.Role), b.Crew.Agent)
		if err != nil {
			return b, err
		}
		var ceiling []string
		for _, tool := range b.Crew.Tools {
			ceiling = append(ceiling, string(tool))
		}
		b.Crew.Tools = nil
		for _, tool := range studio.WorkToolNames(ceiling, work.Work.Kind, b.ProcessTools) {
			b.Crew.Tools = append(b.Crew.Tools, crew.ToolID(tool))
		}
	}
	if b.BudgetConductor != nil {
		conductor := *b.BudgetConductor
		conductor.Project, conductor.Revision, conductor.ConfigDigest = current.Project, current.Revision, current.Digest
		b.BudgetConductor = &conductor
	}
	return b, nil
}
