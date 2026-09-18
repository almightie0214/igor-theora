//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func fixWorkspaceRecoveryFixture(t *testing.T) (*developmentSession, AgentBinding, flow.ExecutionRequest, studio.WorktreeReceipt, studio.RunManifest) {
	t.Helper()
	rt, b := developmentRuntimeWithReview(t, func() string {
		finding, _ := json.Marshal(flow.ReviewFinding{ID: "f", Severity: "P2", Path: "source.txt", StartLine: 1, EndLine: 1, Summary: "missing evidence", Detail: "add a repair record"})
		out, _ := json.Marshal(studio.LoopOutput{Contract: "findings_and_verdict", Summary: "changes needed", Verdict: "fail", Findings: []string{string(finding)}})
		return string(out)
	})
	repo, _, target := developmentRepository(t)
	bundle := developmentBundle()
	addDevelopmentTriage(&bundle)
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	root, scratch := t.TempDir(), t.TempDir()
	toolchain, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	task := DevelopmentTaskConfig{Goal: bundle.ID, Task: bundle.Tasks[0].ID, GoExecutable: toolchain, Stages: map[flow.DevelopmentStage]AgentBinding{}}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFix, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish} {
		next := b
		next.Execution.Scratch = scratch
		next.Development = &DevelopmentBinding{Stage: stage, GitRepository: repo, WorktreeRoot: root, IntegrationGitTarget: target, Assignment: "triage"}
		if stage == flow.DevelopmentReview {
			next.Crew.Agent, next.Crew.Tools = crew.AgentID(crew.RoleReviewer), []crew.ToolID{"workspace.read"}
		}
		task.Stages[stage] = next
	}
	s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: LocalAPIConfig{Project: bundle.Project}, Capacity: 1, Tasks: []DevelopmentTaskConfig{task}}, done: make(chan struct{}), gates: map[string]*sessionGate{}, processes: map[string]*sessionProcess{}}
	planned, err := planSessionTask(bundle.Project, task)
	if err != nil {
		t.Fatal(err)
	}
	b = planned.Stages[flow.DevelopmentImplement]
	q := developmentClaim(t, rt, "workspace-fix-implement", map[flow.NodeID]flow.ExecutionResources{"implement": sessionResources(b)})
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
	settleDevelopmentTriage(t, rt, "local", prior)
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

func TestDevelopmentWorkspaceRecoveryFixUnknownResumesOnWake(t *testing.T) {
	s, b, q, w, prior := fixWorkspaceRecoveryFixture(t)
	ctx := context.Background()
	lock := filepath.Join(w.GitDir, "locked")
	owner, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(w.GitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(lock, []byte("fixture foreign owner"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(lock, owner, 0600) })
	assertFixWorkspaceAdmissionBlocked(t, s, b, q)
	wakeContext, cancel := context.WithCancel(ctx)
	go s.run(wakeContext)
	t.Cleanup(func() { cancel(); <-s.done })
	deadline := time.Now().Add(90 * time.Second)
	for s.observe().Reason == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.observe().Reason == "" {
		t.Fatal("normal session did not observe the unresolved Fix workspace")
	}
	state, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
	if err != nil || state.Run.SlotState != "quarantined" {
		t.Fatal("startup released unconfirmed Fix workspace", state, err)
	}
	currentIndex, err := os.ReadFile(filepath.Join(w.GitDir, "index"))
	if err != nil || !bytes.Equal(index, currentIndex) {
		t.Fatal("blocked recovery changed index", err)
	}
	if err = os.WriteFile(lock, owner, 0600); err != nil {
		t.Fatal(err)
	}
	s.signal.wake()
	resumedRun := waitRecoveredFixRun(t, s, q, deadline)
	assertRecoveredFixWorkspace(t, s, q, w, prior, resumedRun)
	t.Log("normal session wake confirmed original Fix workspace, released exact quarantine, and admitted a new Fix Run in the original Lane")
}

func assertFixWorkspaceAdmissionBlocked(t *testing.T, s *developmentSession, b AgentBinding, q flow.ExecutionRequest) {
	t.Helper()
	ctx := t.Context()
	var before, after int
	if err := s.rt.database.QueryRow("SELECT COUNT(*) FROM studio_http_intents").Scan(&before); err != nil {
		t.Fatal(err)
	}
	_, err := withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, s.rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
		return s.rt.agents.executeClaim(ctx, q, b, settlement)
	})
	if err == nil {
		t.Fatal("invalid Fix registration reached model work")
	}
	if _, err = s.rt.agents.store.NodeRunManifest(ctx, string(q.Project), q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("failed Fix acquired model admission", err)
	}
	if err = s.rt.database.QueryRow("SELECT COUNT(*) FROM studio_http_intents").Scan(&after); err != nil || after != before {
		t.Fatal("failed Fix dispatched a model request", before, after, err)
	}
	if _, _, err = s.rt.agents.replayWorkspaceOperation(ctx, q, b); !errors.Is(err, flow.ErrOperationReplayed) {
		t.Fatal("same Run bypassed unknown workspace operation", err)
	}
	state, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
	if err != nil || state.Class != "effect_unknown" || state.Run.SlotState != "quarantined" {
		t.Fatal("Fix uncertainty not quarantined", state, err)
	}
}

func waitRecoveredFixRun(t *testing.T, s *developmentSession, q flow.ExecutionRequest, deadline time.Time) string {
	t.Helper()
	for time.Now().Before(deadline) {
		runtime, err := s.rt.root.flow.QueryRuntime(t.Context(), q.Project, q.Goal)
		if err != nil {
			t.Fatal(err)
		}
		node := runtime.Nodes[q.Node]
		if node.LatestRun != q.RunID && node.RunState == "succeeded" {
			return node.LatestRun
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Fix workspace wake did not complete: %+v", s.observe())
	return ""
}

func assertRecoveredFixWorkspace(t *testing.T, s *developmentSession, q flow.ExecutionRequest, w studio.WorktreeReceipt, prior studio.RunManifest, run string) {
	t.Helper()
	recovery, err := s.rt.root.flow.WorkspaceRecovery(t.Context(), q.Project, q.RunID)
	if err != nil || recovery.Path != w.Path || recovery.Source.Stage != flow.DevelopmentFix || recovery.Source.Assignment == nil {
		t.Fatal("Fix owner confirmation missing", recovery, err)
	}
	resumed := developmentManifest(t, s.rt, run)
	if resumed.Admission.Execution.Workspace != w.Path || resumed.Admission.Lane != prior.Admission.Lane || resumed.Admission.Fix == nil {
		t.Fatal("new Fix claim lost original workspace or assignment", resumed)
	}
	state, err := s.rt.root.flow.QueryRunDetail(t.Context(), q.Project, q.Goal, q.RunID)
	if err != nil || state.Class != "effect_unknown" || state.Run.SlotState != "" {
		t.Fatal("original failed Run changed", state, err)
	}
}
