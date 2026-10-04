package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectCandidateConfigBuildsOnlyCurrentStage(t *testing.T) {
	p := &ProjectDevelopmentConfig{GitRepository: t.TempDir(), WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(), IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "target"}}
	s := developmentSession{config: DevelopmentSessionConfig{API: LocalAPIConfig{Development: p}}}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentFix, flow.DevelopmentPublish} {
		work := projectStageWork(stage)
		config, binding, special, err := s.projectCandidateConfig(work)
		if err != nil || special || len(config.Stages) != 1 || config.Stages[stage].Development.Stage != stage || binding.Development.Stage != stage {
			t.Fatalf("%s composed non-candidate stages: %+v %+v %v", stage, config.Stages, binding, err)
		}
	}
	input := flow.WorkRequirement{Request: flow.ExecutionRequest{Project: "project", Goal: "goal", Task: "task", WorkUnit: "task-input"}, Work: flow.WorkContract{Kind: "deterministic", IntegrationGitTargetKey: "target"}, Material: flow.ClaimMaterial{TaskDescription: "exact specification", WorkUnit: flow.WorkUnit{ID: "task-input", AuthoredWork: "task-input", ExecutorKey: "development.input"}}}
	config, _, special, err := s.projectCandidateConfig(input)
	if err != nil || !special || len(config.Stages) != 1 || config.Stages[flow.DevelopmentImplement].Development == nil || config.Specification != input.Material.TaskDescription {
		t.Fatal("input prepared unrelated stages", config, err)
	}
}

func TestProjectCandidateAmendedInputKeepsConfiguredAuthority(t *testing.T) {
	p := &ProjectDevelopmentConfig{GitRepository: t.TempDir(), WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(), IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "target"}}
	s := developmentSession{config: DevelopmentSessionConfig{API: LocalAPIConfig{Development: p}}}
	input := flow.WorkRequirement{Request: flow.ExecutionRequest{Project: "project", Goal: "goal", Task: "task", WorkUnit: "amended-input"}, Work: flow.WorkContract{Kind: "executor", IntegrationGitTargetKey: "target"}, Material: flow.ClaimMaterial{WorkUnit: flow.WorkUnit{ID: "amended-input", AuthoredWork: "task-input", SourceWork: "task-input", ExecutorKey: "development.input"}}}
	config, _, special, err := s.projectCandidateConfig(input)
	if err != nil || !special || config.InputNode != input.Material.WorkUnit.ID {
		t.Fatal("amended input lost configured origin", config, err)
	}
	for _, field := range []string{"source", "executor", "target"} {
		invalid := input
		switch field {
		case "source":
			invalid.Material.WorkUnit.AuthoredWork = "other-task-input"
		case "executor":
			invalid.Material.WorkUnit.ExecutorKey = "unconfigured"
		case "target":
			invalid.Work.IntegrationGitTargetKey = "other-target"
		}
		if _, _, _, err := s.projectCandidateConfig(invalid); err == nil {
			t.Fatalf("amended input broadened %s authority", field)
		}
	}
}

func projectStageWork(stage flow.DevelopmentStage) flow.WorkRequirement {
	kind, role := "deterministic", ""
	if stage == flow.DevelopmentImplement || stage == flow.DevelopmentFix || stage == flow.DevelopmentReview {
		kind = "agent"
	}
	switch stage {
	case flow.DevelopmentImplement:
		role = "implementer"
	case flow.DevelopmentFix:
		role = "fixer"
	case flow.DevelopmentReview:
		role = "reviewer"
	}
	return flow.WorkRequirement{Request: flow.ExecutionRequest{Project: "project", Goal: "goal", Task: "task", WorkUnit: flow.WorkID(stage)}, Work: flow.WorkContract{Kind: kind, Stage: stage, Role: role, IntegrationGitTargetKey: "target"}, Material: flow.ClaimMaterial{WorkUnit: flow.WorkUnit{ID: flow.WorkID(stage), ExecutorKey: "development." + string(stage)}}}
}

type candidateCrewFixture struct {
	ctx       context.Context
	rt        *bridgeRuntime
	session   developmentSession
	published crew.ConfigRevision
	project   *ProjectDevelopmentConfig
}

func newCandidateCrewFixture(t *testing.T) candidateCrewFixture {
	t.Helper()
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	published, err := rt.root.crew.Publish(ctx, crewRuntimeFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	return candidateCrewFixture{ctx: ctx, rt: rt, session: developmentSession{rt: rt}, published: published, project: &ProjectDevelopmentConfig{}}
}

func TestCandidateCrewPinsRevisionWithoutSelectingDeterministicStages(t *testing.T) {
	f := newCandidateCrewFixture(t)
	implement := projectStageBinding("project", f.project, flow.DevelopmentImplement)
	prepared, err := f.session.prepareCandidateCrew(f.ctx, projectStageWork(flow.DevelopmentImplement), implement)
	if err != nil || prepared.Crew.Revision != f.published.Revision || prepared.Crew.ConfigDigest != f.published.Digest || prepared.Crew.Agent == "" {
		t.Fatal("fresh candidate did not pin exact Crew", prepared.Crew, err)
	}
	prepare := projectStageBinding("project", f.project, flow.DevelopmentPrepare)
	untouched, err := f.session.prepareCandidateCrew(f.ctx, projectStageWork(flow.DevelopmentPrepare), prepare)
	if err != nil || untouched.Crew.Revision != 0 || untouched.Crew.Agent != "" {
		t.Fatal("deterministic Prepare selected a model employee", untouched.Crew, err)
	}
}

func TestCandidateCrewPinsGateProcessPrincipal(t *testing.T) {
	f := newCandidateCrewFixture(t)
	gate := projectStageBinding(crew.ProjectKey("project"), f.project, flow.DevelopmentGate)
	principal, err := f.session.prepareCandidateCrew(f.ctx, projectStageWork(flow.DevelopmentGate), gate)
	if err != nil || principal.AutoCrew || principal.Crew.Revision != f.published.Revision || principal.Crew.Agent == "" {
		t.Fatal("Gate process principal was not pinned", principal.Crew, err)
	}
}

func TestCandidateCrewPreservesExplicitGateAuthority(t *testing.T) {
	f := newCandidateCrewFixture(t)
	gate := projectStageBinding(crew.ProjectKey("project"), f.project, flow.DevelopmentGate)
	explicit := gate
	explicit.Crew.Agent = "implementer"
	explicit.Crew.Tools = []crew.ToolID{"workspace.read"}
	preserved, err := f.session.prepareCandidateCrew(f.ctx, projectStageWork(flow.DevelopmentGate), explicit)
	if err != nil || preserved.Crew.Agent != explicit.Crew.Agent || len(preserved.Crew.Tools) != 1 || preserved.Crew.Tools[0] != explicit.Crew.Tools[0] {
		t.Fatal("explicit Gate principal or Tool subset changed", preserved.Crew, err)
	}
	snapshot, err := f.rt.root.crew.Resolve(f.ctx, preserved.Crew)
	if err != nil || len(snapshot.Material().Tools) != 1 || snapshot.Material().Tools[0] != explicit.Crew.Tools[0] {
		t.Fatal("preserved Gate subset did not resolve exactly", snapshot.Material(), err)
	}
	explicit.Crew.Tools = []crew.ToolID{}
	denied, err := f.session.prepareCandidateCrew(f.ctx, projectStageWork(flow.DevelopmentGate), explicit)
	if err != nil || denied.Crew.Tools == nil || len(denied.Crew.Tools) != 0 {
		t.Fatal("explicit deny-all Gate Tool subset changed", denied.Crew, err)
	}
	snapshot, err = f.rt.root.crew.Resolve(f.ctx, denied.Crew)
	if err != nil || len(snapshot.Material().Tools) != 0 {
		t.Fatal("deny-all Gate subset gained authority", snapshot.Material(), err)
	}
}
