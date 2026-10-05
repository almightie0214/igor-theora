package bridge

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// prepareSessionCandidate composes one dependency-ready work item. A Role
// failure is retained on that binding so an unrelated candidate can still run.
func (s *developmentSession) prepareSessionCandidate(ctx context.Context, work flow.WorkRequirement) (sessionNode, flow.ExecutionResources, error) {
	task, binding, special, err := s.candidateConfig(work)
	if err != nil {
		return sessionNode{}, flow.ExecutionResources{}, err
	}
	if special {
		return sessionNode{binding: binding, task: task}, flow.ExecutionResources{}, nil
	}
	resources, retained, err := s.plannedSessionResources(ctx, work, binding)
	if err != nil {
		return sessionNode{}, flow.ExecutionResources{}, err
	}
	if !retained {
		binding, err = s.prepareCandidateCrew(ctx, work, binding)
		if err != nil {
			return sessionNode{}, flow.ExecutionResources{}, err
		}
	}
	return sessionNode{binding: binding, task: task}, resources, nil
}

// candidateConfig selects only the current Flow candidate. In particular, an
// invalid future Review/Fix Role cannot prevent an Implement candidate.
func (s *developmentSession) candidateConfig(work flow.WorkRequirement) (DevelopmentTaskConfig, AgentBinding, bool, error) {
	if s.config.API.Development != nil {
		return s.projectCandidateConfig(work)
	}
	for _, configured := range s.config.Tasks {
		if configured.Goal == work.Request.Goal && configured.Task == work.Request.Task {
			return configuredCandidateConfig(configured, work)
		}
	}
	return DevelopmentTaskConfig{}, AgentBinding{}, false, errors.New("unconfigured Task candidate")
}

func configuredCandidateConfig(config DevelopmentTaskConfig, work flow.WorkRequirement) (DevelopmentTaskConfig, AgentBinding, bool, error) {
	config.Workflow = work.Request.WorkflowRun
	node := work.Material.WorkUnit
	if node.AuthoredWork == config.InputNode && node.ExecutorKey == config.InputExecutor {
		config.InputNode = node.ID
		implement, ok := config.Stages[flow.DevelopmentImplement]
		if !ok {
			return config, AgentBinding{}, false, flow.ErrDevelopmentContract
		}
		config.Stages = map[flow.DevelopmentStage]AgentBinding{flow.DevelopmentImplement: implement}
		planned, err := planSessionTask(work.Request.Project, config)
		return planned, AgentBinding{}, true, err
	}
	if node.ReviewTriage != nil && config.TriageExecutor != "" && node.ExecutorKey == config.TriageExecutor {
		return config, AgentBinding{ExecutorKey: node.ExecutorKey}, true, nil
	}
	if work.Work.Stage != "" {
		binding, ok := config.Stages[work.Work.Stage]
		if !ok || binding.Development == nil || binding.Development.Stage != work.Work.Stage || binding.ExecutorKey != node.ExecutorKey {
			return config, AgentBinding{}, false, errors.New("unconfigured stage candidate")
		}
		binding = mainIntegrationBinding(binding, work.Work.MainIntegration)
		config.Stages = map[flow.DevelopmentStage]AgentBinding{work.Work.Stage: binding}
		planned, err := planSessionTask(work.Request.Project, config)
		return planned, planned.Stages[work.Work.Stage], false, err
	}
	binding, err := configuredNodeBinding(config, work)
	if err != nil {
		return config, AgentBinding{}, false, err
	}
	config.Units = map[flow.WorkID]AgentBinding{node.ID: binding}
	return config, binding, false, nil
}

// Authored provenance binds a new WorkUnit to the configured executor.
func configuredNodeBinding(config DevelopmentTaskConfig, work flow.WorkRequirement) (AgentBinding, error) {
	node := work.Material.WorkUnit
	binding, ok := config.Units[node.AuthoredWork]
	if !ok || binding.Development != nil || binding.ExecutorKey != node.ExecutorKey {
		return AgentBinding{}, errors.New("unconfigured executor candidate")
	}
	return binding, nil
}

func (s *developmentSession) projectCandidateConfig(work flow.WorkRequirement) (DevelopmentTaskConfig, AgentBinding, bool, error) {
	configured := *s.config.API.Development
	p := &configured
	if work.Work.MainIntegration {
		p.IntegrationGitTarget.BranchRef = "refs/heads/main"
	}
	project := crew.ProjectKey(work.Request.Project)
	config := DevelopmentTaskConfig{Goal: work.Request.Goal, Task: work.Request.Task, Stages: map[flow.DevelopmentStage]AgentBinding{}, GoExecutable: p.GoExecutable,
		InputNode: flow.WorkID(string(work.Request.Task) + "-input"), InputExecutor: "development.input", Specification: work.Material.TaskDescription, TriageExecutor: "development.triage"}
	config.Workflow = work.Request.WorkflowRun
	if work.Work.IntegrationGitTargetKey != p.IntegrationGitTarget.RepositoryRefKey {
		return config, AgentBinding{}, false, errors.New("candidate integration target is not configured")
	}
	node := work.Material.WorkUnit
	if node.AuthoredWork == config.InputNode && node.ExecutorKey == config.InputExecutor {
		config.InputNode = node.ID
		config.Stages[flow.DevelopmentImplement] = projectStageBinding(project, p, flow.DevelopmentImplement)
		planned, err := planSessionTask(work.Request.Project, config)
		return planned, AgentBinding{}, true, err
	}
	if node.ReviewTriage != nil && node.ExecutorKey == config.TriageExecutor {
		return config, AgentBinding{ExecutorKey: node.ExecutorKey}, true, nil
	}
	if work.Work.Stage != "" {
		binding := projectStageBinding(project, p, work.Work.Stage)
		if binding.ExecutorKey != node.ExecutorKey {
			return config, AgentBinding{}, false, errors.New("candidate executor does not match configured stage")
		}
		config.Stages[work.Work.Stage] = binding
		planned, err := planSessionTask(work.Request.Project, config)
		return planned, planned.Stages[work.Work.Stage], false, err
	}
	if work.Work.Kind == "analysis" || work.Work.Kind == "investigation" {
		binding, err := projectAnalysisCandidate(project, p, work)
		config.Units = map[flow.WorkID]AgentBinding{node.ID: binding}
		return config, binding, false, err
	}
	return config, AgentBinding{}, false, fmt.Errorf("unsupported Project work kind %q", work.Work.Kind)
}

func (s *developmentSession) prepareCandidateCrew(ctx context.Context, work flow.WorkRequirement, binding AgentBinding) (AgentBinding, error) {
	role, needed := candidateCrewRole(work, binding)
	if !needed {
		return binding, nil
	}
	current, err := s.rt.agents.workCrewRevision(ctx, work.Request.Project, binding.Crew)
	if err != nil {
		return binding, err
	}
	request, err := crew.WorkRequest(current, role, candidateCrewAgent(work, binding))
	if err != nil {
		binding.Crew.Project, binding.Crew.Revision, binding.Crew.ConfigDigest = current.Project, current.Revision, current.Digest
		binding.AdmissionError = err
		return binding, nil
	}
	request, err = candidateCrewTools(request, work, binding)
	if err != nil {
		binding.AdmissionError = err
		return binding, nil
	}
	binding.Crew = request
	if binding.BudgetConductor != nil {
		conductor := *binding.BudgetConductor
		conductor.Project, conductor.Revision, conductor.ConfigDigest = current.Project, current.Revision, current.Digest
		binding.BudgetConductor = &conductor
	}
	return binding, nil
}

func candidateCrewRole(work flow.WorkRequirement, binding AgentBinding) (crew.RoleID, bool) {
	if binding.Development != nil && binding.Development.Stage == flow.DevelopmentGate {
		return crew.RoleImplementer, true
	}
	return crew.RoleID(work.Work.Role), binding.AutoCrew
}

func candidateCrewAgent(work flow.WorkRequirement, binding AgentBinding) crew.AgentID {
	if binding.Crew.Agent != "" {
		return binding.Crew.Agent
	}
	if work.Assignment != nil {
		return crew.AgentID(work.Assignment.Agent)
	}
	return crew.AgentID(work.Work.Agent)
}

func candidateCrewTools(request crew.ResolveRequest, work flow.WorkRequirement, binding AgentBinding) (crew.ResolveRequest, error) {
	if binding.AutoCrew {
		request.Tools = implementedWorkTools(request.Tools, work.Work.Kind, binding.ProcessTools)
		return request, nil
	}
	explicit := binding.Crew.Agent != "" || binding.Crew.Revision != 0 || binding.Crew.ConfigDigest != (crew.Digest{}) || binding.Crew.Tools != nil
	if !explicit {
		return request, nil
	}
	for _, tool := range binding.Crew.Tools {
		if !slices.Contains(request.Tools, tool) {
			return request, fmt.Errorf("Gate Tool %q exceeds prepared Crew authority", tool)
		}
	}
	request.Tools = make([]crew.ToolID, len(binding.Crew.Tools))
	copy(request.Tools, binding.Crew.Tools)
	return request, nil
}

func implementedWorkTools(ceiling []crew.ToolID, kind string, process bool) []crew.ToolID {
	names := make([]string, 0, len(ceiling))
	for _, tool := range ceiling {
		names = append(names, string(tool))
	}
	selected := studio.WorkToolNames(names, kind, process)
	out := make([]crew.ToolID, 0, len(selected))
	for _, tool := range selected {
		out = append(out, crew.ToolID(tool))
	}
	return out
}
