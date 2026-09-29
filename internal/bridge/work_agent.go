package bridge

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func (a *agentRuntime) assignedCrew(ctx context.Context, q flow.ExecutionRequest, request crew.ResolveRequest) (crew.CrewSnapshot, error) {
	work, err := a.root.flow.QueryWorkRequirement(ctx, q)
	if err != nil {
		return crew.CrewSnapshot{}, err
	}
	request, err = assignedCrewRequest(work, request)
	if err != nil {
		return crew.CrewSnapshot{}, err
	}
	snapshot, err := a.root.crew.Resolve(ctx, request)
	if err != nil {
		return snapshot, err
	}
	m := snapshot.Material()
	if err := validateCrewWork(work, m); err != nil {
		return crew.CrewSnapshot{}, err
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
	return snapshot, validateCrewWork(work, m)
}

// Compare the Crew snapshot with Flow's current assignment and source-author
// requirements before recording an assignment or admitting a returned identity.
func validateCrewWork(work flow.WorkRequirement, m crew.SnapshotMaterial) error {
	if work.Work.Agent != "" && work.Work.RoleSourceRun == "" && string(m.Agent.ID) != work.Work.Agent {
		return fmt.Errorf("Crew identity does not match Flow original author")
	}
	if work.Work.Role != "" && string(m.Role.ID) != work.Work.Role {
		return fmt.Errorf("Crew Role does not match Flow work requirement")
	}
	if work.Work.Output != "" && string(m.Role.Output) != work.Work.Output {
		return fmt.Errorf("Crew output does not match Flow work requirement")
	}
	if work.Assignment != nil && (flow.WorkAgent{Agent: string(m.Agent.ID), Role: string(m.Role.ID)}) != work.Assignment.WorkAgent {
		return fmt.Errorf("Crew identity does not match recorded work assignment")
	}
	return nil
}

// Resolve fresh bindings only after retained admission/continuation lookup.
// A supplied exact revision remains frozen; Project bindings start unselected.
func (a *agentRuntime) prepareWorkCrew(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	if b.AdmissionError != nil {
		return b, b.AdmissionError
	}
	work, err := a.root.flow.QueryWorkRequirement(ctx, q)
	if err != nil {
		return b, err
	}
	b.Crew, err = assignedCrewRequest(work, b.Crew)
	if err != nil {
		return b, err
	}
	current, err := a.workCrewRevision(ctx, q.Project, b.Crew)
	if err != nil {
		return b, err
	}
	return prepareWorkCrewRevision(current, work, b)
}

func assignedCrewRequest(work flow.WorkRequirement, request crew.ResolveRequest) (crew.ResolveRequest, error) {
	if work.Assignment == nil {
		return request, nil
	}
	request.Agent = crew.AgentID(work.Assignment.Agent)
	hasRevision := work.Assignment.CrewRevision != 0
	hasDigest := work.Assignment.CrewDigest != ([32]byte{})
	if hasRevision != hasDigest {
		return request, fmt.Errorf("Flow work assignment has incomplete Crew identity")
	}
	if hasRevision {
		request.Revision = work.Assignment.CrewRevision
		request.ConfigDigest = crew.Digest(work.Assignment.CrewDigest)
	}
	return request, nil
}

func (a *agentRuntime) workCrewRevision(ctx context.Context, project flow.ProjectKey, request crew.ResolveRequest) (crew.ConfigRevision, error) {
	if request.Revision == 0 {
		return a.root.crew.QueryCurrent(ctx, crew.ProjectKey(project))
	}
	current, err := a.root.crew.Query(ctx, crew.ProjectKey(project), request.Revision)
	if err == nil && current.Digest != request.ConfigDigest {
		return crew.ConfigRevision{}, crew.ErrRevisionConflict
	}
	return current, err
}

func prepareWorkCrewRevision(current crew.ConfigRevision, work flow.WorkRequirement, b AgentBinding) (AgentBinding, error) {
	b.Crew.Project, b.Crew.Revision, b.Crew.ConfigDigest = current.Project, current.Revision, current.Digest
	if work.Assignment != nil {
		b.Crew.Agent = crew.AgentID(work.Assignment.Agent)
	} else if work.Work.Agent != "" {
		b.Crew.Agent = crew.AgentID(work.Work.Agent)
	}
	if b.AutoCrew {
		request, err := crew.WorkRequest(current, crew.RoleID(work.Work.Role), b.Crew.Agent)
		if err != nil {
			return b, err
		}
		b.Crew = request
		b.Crew.Tools = implementedWorkTools(request.Tools, work.Work.Kind, b.ProcessTools)
	}
	if b.BudgetConductor != nil {
		conductor := *b.BudgetConductor
		conductor.Project, conductor.Revision, conductor.ConfigDigest = current.Project, current.Revision, current.Digest
		b.BudgetConductor = &conductor
	}
	return b, nil
}

// flowWorkAgentRegistry is the narrow Crew-to-Flow read adapter. Selection stays
// in Flow; Bridge only converts detached owner facts without adding authority.
func flowWorkAgentRegistry(current crew.WorkRegistry) flow.WorkAgentRegistry {
	out := flow.WorkAgentRegistry{Project: flow.ProjectKey(current.Project), Revision: current.Revision, Digest: current.Digest}
	for _, candidate := range current.Candidates {
		out.Candidates = append(out.Candidates, flow.WorkAgentCandidate{
			WorkAgent: flow.WorkAgent{Agent: string(candidate.Agent), Role: string(candidate.Role)},
			Output:    string(candidate.Output), Skills: candidate.Skills, Tools: candidate.Tools,
		})
	}
	return out
}
