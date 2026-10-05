//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionMissingPrerequisitePipeline(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	installPrerequisiteModel(t, f)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	waitPrerequisitePublication(t, f)
}

func waitPrerequisitePublication(t *testing.T, f *sessionFixture) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[f.bundle.Tasks[0].ID] == flow.TaskSucceeded {
			assertPrerequisitePipeline(t, f)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	items, _ := f.server.runtime.root.flow.QueryPrerequisites(ctx, "project")
	t.Logf("prerequisites: %+v", items)
	state, _ := f.server.runtime.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
	for id, n := range state.Units {
		detail, _ := f.server.runtime.root.flow.QueryRunDetail(ctx, "project", f.bundle.ID, n.LatestRun)
		t.Logf("node %s %+v detail=%+v", id, n, detail)
	}
	t.Logf("development observation: %+v", f.server.development.observe())
	t.Fatal("missing prerequisite pipeline did not reach publication")
}

type prerequisiteTestLog struct{ t *testing.T }

func (l prerequisiteTestLog) Write(raw []byte) (int, error) {
	l.t.Log(string(raw))
	return len(raw), nil
}

func installPrerequisiteModel(t *testing.T, f *sessionFixture, invalidFirst ...bool) func() {
	t.Helper()
	m := &prerequisiteModelFixture{t: t, f: f, calls: map[string]int{}, invalidFirst: len(invalidFirst) > 0 && invalidFirst[0]}
	server := httptest.NewServer(projectBudgetModel(t, m.serveHTTP, nil))
	t.Cleanup(server.Close)
	bind := func() {
		rt := f.server.runtime
		studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), server.Client(), server.URL}})
		rt.agents = newAgentRuntime(rt.root)
	}
	bind()
	return bind
}

type prerequisiteModelFixture struct {
	t            *testing.T
	f            *sessionFixture
	mu           sync.Mutex
	calls        map[string]int
	analysis     int
	invalidFirst bool
}

func (m *prerequisiteModelFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var request struct{ Tools []struct{ Name string } }
	if json.Unmarshal(raw, &request) != nil {
		m.t.Error("bad request")
		return
	}
	if len(request.Tools) == 0 {
		m.serveAnalysis(w)
		return
	}
	if !prerequisiteHasWorkspaceWrite(request.Tools) {
		fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed exact candidate","verdict":"pass","findings":[]}`, "", ""))
		return
	}
	phase, count := m.nextWorkCall()
	m.serveWork(w, raw, phase, count)
}

func (m *prerequisiteModelFixture) serveAnalysis(w http.ResponseWriter) {
	m.mu.Lock()
	m.analysis++
	invalid := m.invalidFirst && m.analysis == 1
	m.mu.Unlock()
	body := prerequisiteDesignResponse(m.t, m.f, invalid)
	fmt.Fprint(w, developmentStream(string(body), "", ""))
}

func prerequisiteHasWorkspaceWrite(tools []struct{ Name string }) bool {
	for _, tool := range tools {
		if tool.Name == "workspace_write" {
			return true
		}
	}
	return false
}

func (m *prerequisiteModelFixture) nextWorkCall() (string, int) {
	phase := prerequisiteWorkerPhase(m.t, m.f)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls[phase]++
	return phase, m.calls[phase]
}

func (m *prerequisiteModelFixture) serveWork(w http.ResponseWriter, raw []byte, phase string, count int) {
	if phase == "resume" && count == 1 {
		args, _ := json.Marshal(map[string]any{"source": "input:prerequisite", "offset": 0, "limit": 32768})
		fmt.Fprint(w, developmentStream("", "source_read", string(args)))
		return
	}
	if count == 1 {
		path, content := "partial.txt", "partial B work\n"
		if phase == "C" {
			path, content = "prerequisite.txt", "answer=42\n"
		}
		args, _ := json.Marshal(map[string]string{"path": path, "content": content})
		fmt.Fprint(w, developmentStream("", "workspace_write", string(args)))
		return
	}
	if phase == "resume" && count == 2 {
		m.serveResolvedWrite(w, raw)
		return
	}
	if phase == "B" {
		body, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "B wrote partial work but needs a missing prerequisite", Stop: &studio.WorkStop{Reason: "missing input", Completed: []string{"partial B work"}, Remaining: []string{"finish B"}, Evidence: []string{"missing answer"}, ResumeCondition: "derived answer is accepted", NextAction: "produce the prerequisite", MissingPrerequisite: &studio.MissingPrerequisiteReport{Reason: "missing answer", Resume: "retain partial B work; use the derived answer"}}})
		fmt.Fprint(w, developmentStream(string(body), "", ""))
		return
	}
	summary := "B used the derived answer"
	if phase == "C" {
		summary = "answer=42; missing derivation resolved"
	}
	body, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: summary})
	fmt.Fprint(w, developmentStream(string(body), "", ""))
}

func (m *prerequisiteModelFixture) serveResolvedWrite(w http.ResponseWriter, raw []byte) {
	if !strings.Contains(string(raw), "answer=42; missing derivation resolved") || !strings.Contains(string(raw), "Implementation") || !strings.Contains(string(raw), "SubmissionDigest") {
		m.t.Error("B could not read C's accepted implementation input")
	}
	args, _ := json.Marshal(map[string]string{"path": "resolved.txt", "content": "resolved=42\n"})
	fmt.Fprint(w, developmentStream("", "workspace_write", string(args)))
}

func TestPrerequisiteRejectsStaleWorkspace(t *testing.T) {
	for _, mutation := range []string{"tracked", "untracked", "head"} {
		t.Run(mutation, func(t *testing.T) {
			f := newProductPipelineFixture(t, true, nil)
			installConflictModel(t, f, flow.ConflictOriginalImplementer)
			installPrerequisiteModel(t, f)
			registerConflictTask(t, f, flow.ConflictOriginalImplementer)
			item := waitPrerequisiteSource(t, f)
			scope, err := f.server.development.taskProcessScope(t.Context(), item.Source.Goal, item.Source.Task, item.Source.WorkUnit)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.server.validatePrerequisiteSource(t.Context(), item.Source, scope); err != nil {
				t.Fatal("fresh stopped workspace failed owner validation", err)
			}
			manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", item.Source.Run)
			if err != nil {
				t.Fatal(err)
			}
			workspace, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), manifest)
			if err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "tracked":
				if err = os.WriteFile(filepath.Join(workspace.Path, "partial.txt"), []byte("tampered\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "untracked":
				if err = os.WriteFile(filepath.Join(workspace.Path, "foreign.txt"), []byte("foreign\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "head":
				if err = os.WriteFile(filepath.Join(workspace.Path, "foreign.txt"), []byte("committed foreign\n"), 0600); err != nil {
					t.Fatal(err)
				}
				developmentGit(t, workspace.Path, "add", "foreign.txt")
				developmentGit(t, workspace.Path, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "-c", "core.hooksPath=", "commit", "-qm", "foreign")
			}
			if err = f.server.validatePrerequisiteSource(t.Context(), item.Source, scope); !errors.Is(err, flow.ErrPrerequisite) {
				t.Fatal("stale workspace was accepted", mutation, err)
			}
			items, err := f.server.runtime.root.flow.QueryPrerequisites(t.Context(), "project")
			if err != nil || len(items) != 1 || items[0].Applied != nil {
				t.Fatal("stale workspace mutated prerequisite graph", items, err)
			}
		})
	}
}

func waitPrerequisiteSource(t *testing.T, f *sessionFixture) flow.PrerequisiteQuery {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		items, err := f.server.runtime.root.flow.QueryPrerequisites(t.Context(), "project")
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 1 {
			return items[0]
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("prerequisite source not observed")
	return flow.PrerequisiteQuery{}
}

func prerequisiteDesignResponse(t *testing.T, f *sessionFixture, invalid bool) []byte {
	t.Helper()
	items, err := f.server.runtime.root.flow.QueryInvestigations(context.Background(), "project")
	if err != nil || len(items) != 1 || items[0].Analysis == nil {
		t.Error("design source unavailable", err)
		return nil
	}
	n := items[0]
	state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", n.Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(context.Background(), "project", state.Units[n.Analysis.WorkUnit].LatestRun)
	if err != nil {
		t.Fatal(err)
	}
	admission := manifest.Admission.Origin.WorkExecution.WorkflowRun
	var inputs map[string]flow.ArtifactBinding
	if err = json.Unmarshal(manifest.Admission.Origin.WorkExecution.Inputs, &inputs); err != nil {
		t.Fatal(err)
	}
	plan := flow.InvestigationPlan{Source: n.Source.Run, ResultDigest: n.Source.ResultDigest, ExpectedWorkflowRun: admission, Guidance: "insert the missing value derivation and resume the same work", Evidence: []string{inputs["specification"].ID}, Prerequisite: &flow.InvestigationPrerequisite{Reason: "the same Task needs the missing value", Work: "Produce answer=42 in prerequisite.txt", Result: "answer=42 and explanation", Role: "implementer", Input: "specification", Output: "implementation"}}
	if invalid {
		plan.Prerequisite.Role = "reviewer"
	}
	proposal := map[string]any{
		"Source":              plan.Source,
		"ResultDigest":        plan.ResultDigest,
		"ExpectedWorkflowRun": plan.ExpectedWorkflowRun,
		"Guidance":            plan.Guidance,
		"Evidence":            plan.Evidence,
		"Prerequisite":        plan.Prerequisite,
	}
	body, _ := json.Marshal(map[string]any{"contract": "repair_proposal", "summary": "insert the missing value derivation", "action": "continue_work", "investigation": proposal})
	return body
}

func prerequisiteWorkerPhase(t *testing.T, f *sessionFixture) string {
	t.Helper()
	ctx := context.Background()
	items, err := f.server.runtime.root.flow.QueryPrerequisites(ctx, "project")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || items[0].Applied == nil {
		return "B"
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", items[0].Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if state.Units[items[0].Applied.WorkUnit].RunState == "succeeded" {
		return "resume"
	}
	return "C"
}

func assertPrerequisitePipeline(t *testing.T, f *sessionFixture) {
	t.Helper()
	ctx := context.Background()
	owner := f.server.runtime.root.flow
	items, err := owner.QueryPrerequisites(ctx, "project")
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if item.Applied == nil {
		t.Fatal("missing checkpoints", item)
	}
	investigations, err := owner.QueryInvestigations(ctx, "project")
	if err != nil || len(investigations) != 1 || investigations[0].Decision == nil || !investigations[0].Decision.Resumed {
		t.Fatal("missing common investigation receipt", investigations, err)
	}
	next := assertPrerequisiteContinuationIdentity(t, f, item)
	assertPrerequisiteWorkAndPublication(t, f, next)
	t.Log("ordinary API/Flow/Studio/Maestro pipeline: B partial work -> settled block -> Conductor design -> atomic C insertion -> release -> C -> same B Lane/workspace and budget lineage -> fresh Gate/independent Review -> actual target; provider wire fixture, no live provider")
}

func assertPrerequisiteContinuationIdentity(t *testing.T, f *sessionFixture, item flow.PrerequisiteQuery) studio.RunManifest {
	t.Helper()
	ctx := context.Background()
	previous, err := f.server.runtime.agents.store.WorkExecutionManifest(ctx, "project", item.Source.Run)
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", item.Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.server.runtime.agents.store.WorkExecutionManifest(ctx, "project", state.Units[item.Source.WorkUnit].LatestRun)
	if err != nil {
		t.Fatal(err)
	}
	if previous.ID == next.ID || previous.Admission.Lane != next.Admission.Lane || previous.Admission.CrewDigest != next.Admission.CrewDigest || previous.Admission.Execution.Workspace != next.Admission.Execution.Workspace || next.Admission.Budget.PreviousRun != previous.ID {
		t.Fatal("B continuity lost", previous, next)
	}
	if reflect.DeepEqual(previous.Admission.Origin.WorkExecution.Inputs, next.Admission.Origin.WorkExecution.Inputs) {
		t.Fatal("C input absent")
	}
	return next
}

func assertPrerequisiteWorkAndPublication(t *testing.T, f *sessionFixture, next studio.RunManifest) {
	t.Helper()
	proof, err := f.server.runtime.agents.store.InspectRepairSource(context.Background(), "project", next.Admission.Origin.WorkExecution.RunID, studio.BudgetSnapshot{})
	if err != nil {
		t.Fatal(err)
	}
	if !proof.EffectsSettled || proof.Budget.Steps < 4 || len(proof.Budget.InvocationMeters) < 4 {
		t.Fatal("lost cumulative B use", proof.Budget)
	}
	data, err := os.ReadFile(filepath.Join(next.Admission.Execution.Workspace, "partial.txt"))
	if err != nil || string(data) != "partial B work\n" {
		t.Fatal(string(data), err)
	}
	head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef)
	content := developmentGit(t, f.target.GitRepository, "show", strings.TrimSpace(head)+":resolved.txt")
	if !strings.Contains(content, "resolved=42") {
		t.Fatal("actual target lacks resumed result", content)
	}
	partial := developmentGit(t, f.target.GitRepository, "show", strings.TrimSpace(head)+":partial.txt")
	if !strings.Contains(partial, "partial B work") {
		t.Fatal("partial work not published")
	}
}
