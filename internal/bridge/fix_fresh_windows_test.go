//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentFreshFixKeepsAssignmentInNewWorkspace(t *testing.T) {
	s, _, stopped, oldWorkspace, implementation := freshFixWorkspaceFixture(t)
	q, b := freshBridgeFixClaim(t, s, stopped)
	if err := os.Rename(oldWorkspace.Path, oldWorkspace.Path+".preserved"); err != nil {
		t.Fatal(err)
	}
	bound, err := s.bindFix(t.Context(), q, b)
	if err != nil {
		t.Fatal("fresh family Fix binding", err)
	}
	material, err := s.rt.root.flow.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	m, w, _, err := s.rt.agents.developmentModelScope(t.Context(), q, bound, material)
	if err != nil {
		t.Fatal("fresh Fix scope", err)
	}
	if w.Path == oldWorkspace.Path || w.Origin != developmentOrigin(q) || m.Admission.Lane == implementation.Admission.Lane || m.Admission.Fix == nil || m.Admission.Recovery == nil {
		t.Fatal("fresh Fix selected prior workspace/context or lost account", w, m.Admission)
	}
	replay, replayWorkspace, _, err := s.rt.agents.developmentModelScope(t.Context(), q, bound, material)
	if err != nil || !reflect.DeepEqual(replay, m) || replayWorkspace != w {
		t.Fatal("scope replay changed fresh admission", err)
	}
}

func freshBridgeFixClaim(t *testing.T, s *developmentSession, stopped flow.ExecutionRequest) (flow.ExecutionRequest, AgentBinding) {
	t.Helper()
	r := s.rt.root.flow
	stop := fakeResult(stopped)
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	scope, err := r.QueryExecutionScope(t.Context(), stopped.Project)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.AbortExecutionStart(t.Context(), stopped.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	startFlowFixture(t, r, stopped.Project, "fresh-fix-start")
	command, err := r.PlanTaskCompletionRecovery(t.Context(), stopped.Project, stopped.Goal, stopped.Task)
	if err != nil {
		t.Fatal(err)
	}
	owner, ownerName, err := s.taskCompletionOwnerEvidence(t.Context(), command)
	if err != nil {
		t.Fatal(ownerName, err)
	}
	command.OwnerEvidence = &owner
	if _, err = r.RecoverTaskCompletion(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	planned, err := planSessionTask(stopped.Project, s.config.Tasks[0])
	if err != nil {
		t.Fatal(err)
	}
	b := planned.Stages[flow.DevelopmentFix]
	q := developmentClaim(t, s.rt, "fresh-fix", freshBridgeFixResources(t, s, b))
	if q.FreshRecovery == nil || q.ContextKey == stopped.ContextKey || q.ContextSourceRun != "" || q.WorkspaceSourceRun != "" {
		t.Fatal("fresh Fix did not select source-free family", q)
	}
	return q, b
}

func freshBridgeFixResources(t *testing.T, s *developmentSession, b AgentBinding) map[flow.WorkID]flow.ExecutionResources {
	t.Helper()
	d := b.Development
	resources := developmentResources(currentDevelopmentBundle(t, s.rt), d.WorktreeRoot, d.GitRepository, d.IntegrationGitTarget.RepositoryRefKey)
	for node, scope := range resources {
		scope.WritePaths = append(scope.WritePaths, b.Execution.Scratch)
		resources[node] = scope
	}
	return resources
}

func freshFixWorkspaceFixture(t *testing.T) (*developmentSession, AgentBinding, flow.ExecutionRequest, studio.WorktreeReceipt, studio.RunManifest) {
	t.Helper()
	rt, b := developmentRuntimeWithReview(t, func() string {
		finding, _ := json.Marshal(flow.ReviewFinding{ID: "f", Severity: "P2", Path: "source.txt", StartLine: 1, EndLine: 1, Summary: "missing evidence", Detail: "add a repair record"})
		out, _ := json.Marshal(studio.LoopOutput{Contract: "findings_and_verdict", Summary: "changes needed", Verdict: "fail", Findings: []string{string(finding)}})
		return string(out)
	})
	repo, _, target := developmentRepository(t)
	bundle := developmentBundle()
	bundle.Tasks[0].Workflow.Development.ReviewTriage = &flow.DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *bundle.Tasks[0].Workflow.Units[0].Policy}
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	root, scratch := t.TempDir(), t.TempDir()
	toolchain, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	task := DevelopmentTaskConfig{Goal: bundle.ID, Task: bundle.Tasks[0].ID, GoExecutable: toolchain, TriageExecutor: "operator-triage", Stages: map[flow.DevelopmentStage]AgentBinding{}}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFix, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish} {
		next := b
		next.Execution.Scratch = scratch
		next.Development = &DevelopmentBinding{Stage: stage, GitRepository: repo, WorktreeRoot: root, IntegrationGitTarget: target}
		if stage == flow.DevelopmentReview {
			next.Crew.Agent, next.Crew.Tools = crew.AgentID(crew.RoleReviewer), []crew.ToolID{"workspace.read"}
		}
		task.Stages[stage] = next
	}
	s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: LocalAPIConfig{Project: bundle.Project}, Tasks: []DevelopmentTaskConfig{task}}, done: make(chan struct{}), gates: map[string]*sessionGate{}, processes: map[string]*sessionProcess{}}
	planned, err := planSessionTask(bundle.Project, task)
	if err != nil {
		t.Fatal(err)
	}
	b = planned.Stages[flow.DevelopmentImplement]
	q := developmentClaim(t, rt, "workspace-fix-implement", map[flow.WorkID]flow.ExecutionResources{"implement": sessionResources(b)})
	if err = s.allocateTaskPaths(context.Background(), q, b); err != nil {
		t.Fatal(err)
	}
	executeDevelopmentFixture(t, rt, q, b)
	prior := developmentManifest(t, rt, q.RunID)
	w, err := studio.ReadWorktreeReceipt(context.Background(), prior.Admission.Execution.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	reviewDevelopmentFixture(t, rt, b, "workspace-fix-review")
	triage := developmentClaim(t, rt, "fresh-triage", nil)
	command, err := s.executeSessionTriage(t.Context(), triage, task)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.flow.SettleDevelopmentResult(t.Context(), command, ""); err != nil {
		t.Fatal(err)
	}
	b = planned.Stages[flow.DevelopmentFix]
	b.Development.Workspace = &w
	b.FixPreviousLane, b.Execution = &prior.Admission.Lane, prior.Admission.Execution
	resources := developmentResources(currentDevelopmentBundle(t, rt), b.Development.WorktreeRoot, repo, target.RepositoryRefKey)
	for node, scope := range resources {
		scope.WritePaths = append(scope.WritePaths, b.Execution.Scratch)
		resources[node] = scope
	}
	q = developmentClaim(t, rt, "workspace-fix-damaged", resources)
	return s, b, q, w, prior
}
