//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionSelectionNativePerspectiveJourney(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	grantInvestigationRead(t, f)
	worker := &perspectiveWireFixture{t: t, f: f, calls: map[string]int{}}
	model := httptest.NewServer(projectBudgetModel(t, worker.serveHTTP, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	waitPerspectiveCompletion(t, f)
	assertNativePerspectiveSelection(t, f, worker)
}

func waitPerspectiveCompletion(t *testing.T, f *sessionFixture) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[f.bundle.Tasks[0].ID] == flow.TaskSucceeded {
			waitProductCompletion(t, f, f.bundle, 2)
			return
		}
		if observation := f.server.development.observe(); observation.AdmissionError != "" {
			t.Fatal("current admission failed", observation)
		}
		time.Sleep(100 * time.Millisecond)
	}
	items, _ := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
	t.Log("actual owner investigation", items)
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("native fresh perspective did not reach actual publication")
}

type perspectiveWireFixture struct {
	t     *testing.T
	f     *sessionFixture
	mu    sync.Mutex
	calls map[string]int
}

func (m *perspectiveWireFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var request investigationWireRequest
	if json.Unmarshal(raw, &request) != nil {
		m.t.Error("invalid wire request")
		return
	}
	request.Tools = slices.DeleteFunc(request.Tools, func(tool struct{ Name string }) bool { return tool.Name == "context_update" })
	items, err := m.f.server.runtime.root.flow.QueryInvestigations(m.t.Context(), "project")
	if err != nil {
		m.t.Error(err)
		return
	}
	if investigationAnalysisRequest(request) {
		m.mu.Lock()
		m.calls["analysis"]++
		call := m.calls["analysis"]
		m.mu.Unlock()
		if serveInvestigationCorrection(w, call, "") {
			return
		}
		serveFreshPerspectivePlan(m.t, m.f, w, items)
		return
	}
	write := slices.ContainsFunc(request.Tools, func(tool struct{ Name string }) bool { return tool.Name == "workspace_write" })
	if !write {
		m.serveReview(w)
		return
	}
	phase := "source"
	if len(items) == 1 && items[0].Decision != nil && items[0].Decision.Resumed {
		phase = "continuation"
	}
	if m.currentFix() {
		phase = "fix"
	}
	m.mu.Lock()
	m.calls[phase]++
	call := m.calls[phase]
	m.mu.Unlock()
	m.serveWork(w, raw, phase, call)
}

func (m *perspectiveWireFixture) serveWork(w http.ResponseWriter, raw []byte, phase string, call int) {
	if phase == "continuation" || phase == "fix" {
		if strings.Contains(string(raw), "A_ONLY_TRANSCRIPT_MARKER") {
			m.t.Error("fresh B automatically injected A's transcript")
		}
		if phase == "fix" {
			servePerspectiveFix(w, call)
		} else {
			serveInvestigationWork(m.t, w, raw, phase, "", call)
		}
		return
	}
	servePerspectiveSource(w, call)
}

func (m *perspectiveWireFixture) serveReview(w http.ResponseWriter) {
	m.mu.Lock()
	m.calls["review"]++
	call := m.calls["review"]
	m.mu.Unlock()
	if call == 1 {
		finding, _ := json.Marshal(flow.ReviewFinding{ID: "F-B", Severity: "P2", Path: "resolved.txt", StartLine: 1, EndLine: 1, Summary: "Update the resolved marker", Detail: "The final resolved marker must read fixed perspective."})
		output, _ := json.Marshal(studio.LoopOutput{Contract: "findings_and_verdict", Summary: "resolved marker needs the requested correction", Verdict: "fail", Findings: []string{string(finding)}})
		fmt.Fprint(w, developmentStream(string(output), "", ""))
		return
	}
	fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed the exact corrected candidate","verdict":"pass","findings":[]}`, "", ""))
}

func (m *perspectiveWireFixture) currentFix() bool {
	state, err := m.f.server.runtime.root.flow.QueryRuntime(m.t.Context(), "project", m.f.bundle.ID)
	if err != nil {
		m.t.Error(err)
		return false
	}
	for _, task := range state.Snapshot.Bundle.Tasks {
		for _, binding := range task.Workflow.Development.Units {
			if binding.Stage == flow.DevelopmentFix && state.Snapshot.Units[binding.ID].State == flow.WorkRunning {
				return true
			}
		}
	}
	return false
}

func servePerspectiveFix(w http.ResponseWriter, call int) {
	if call == 1 {
		args, _ := json.Marshal(map[string]any{"files": []studio.PatchFile{{Path: "resolved.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: "retained work", New: "fixed perspective"}}}}})
		fmt.Fprint(w, developmentStream("", "workspace_patch", string(args)))
		return
	}
	output := studio.LoopOutput{Contract: "implementation_result", Summary: "fixed the marker and retained current work", Dispositions: []studio.FindingDisposition{{Finding: "F-B", Status: "applied", Evidence: "Updated resolved.txt from retained work to fixed perspective and verified the exact file."}}}
	raw, _ := json.Marshal(output)
	fmt.Fprint(w, developmentStream(string(raw), "", ""))
}

func servePerspectiveSource(w http.ResponseWriter, call int) {
	var tool string
	var args any
	switch call {
	case 1:
		tool, args = "workspace_write", map[string]string{"path": "staged.txt", "content": "index version\n"}
	case 2:
		tool, args = "process_run", map[string]any{"executable": "git", "args": []string{"add", "staged.txt"}}
	case 3:
		tool, args = "workspace_patch", map[string]any{"files": []studio.PatchFile{{Path: "staged.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: "index version", New: "working version"}}}}}
	case 4:
		tool, args = "workspace_write", map[string]string{"path": "untracked.txt", "content": "retained untracked\n"}
	default:
		output := studio.LoopOutput{Contract: "implementation_result", Summary: "A_ONLY_TRANSCRIPT_MARKER", Stop: &studio.WorkStop{Reason: "A_ONLY_TRANSCRIPT_MARKER: reassess this hypothesis", Completed: []string{"preserved partial work"}, Remaining: []string{"finish scoped work"}, Evidence: []string{"supplied specification"}, ResumeCondition: "judge the original evidence", NextAction: "investigate the interpretation"}}
		raw, _ := json.Marshal(output)
		fmt.Fprint(w, developmentStream(string(raw), "", ""))
		return
	}
	raw, _ := json.Marshal(args)
	fmt.Fprint(w, developmentStream("", tool, string(raw)))
}

func serveFreshPerspectivePlan(t *testing.T, f *sessionFixture, w http.ResponseWriter, items []flow.InvestigationQuery) {
	if len(items) != 1 || items[0].Analysis == nil {
		t.Error("missing exact investigation")
		return
	}
	item := items[0]
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", item.Source.Goal)
	if err != nil {
		t.Error(err)
		return
	}
	m, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", state.Units[item.Analysis.WorkUnit].LatestRun)
	if err != nil {
		t.Error(err)
		return
	}
	var inputs map[string]flow.ArtifactBinding
	if err = json.Unmarshal(m.Admission.Origin.WorkExecution.Inputs, &inputs); err != nil {
		t.Error(err)
		return
	}
	plan := flow.InvestigationPlan{Source: item.Source.Run, ResultDigest: item.Source.ResultDigest, ExpectedWorkflowRun: m.Admission.Origin.WorkExecution.WorkflowRun, Guidance: "Use a fresh perspective, preserve partial.txt and write resolved.txt. Verify the prior hypothesis against the supplied specification.", ResumeCondition: flow.InvestigationResumeCondition{Input: "specification", Digest: m.Admission.Origin.WorkExecution.Material.Inputs["specification"].Digest}, Evidence: []string{inputs["specification"].ID}, FreshPerspective: true}
	raw, _ := json.Marshal(map[string]any{"contract": "repair_proposal", "summary": "original evidence warrants a fresh perspective", "action": "continue_work", "investigation": plan})
	fmt.Fprint(w, developmentStream(string(raw), "", ""))
}

func assertNativePerspectiveSelection(t *testing.T, f *sessionFixture, wire *perspectiveWireFixture) {
	t.Helper()
	items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
	if err != nil || len(items) != 1 || items[0].Decision == nil || !items[0].Decision.Resumed {
		t.Fatal("missing accepted perspective judgment", items, err)
	}
	a, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", items[0].Source.Run)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := f.server.runtime.root.flow.QueryWorkContextSelection(t.Context(), "project", a.Admission.Origin.WorkExecution.WorkflowRun, a.Admission.Origin.WorkExecution.SessionPurpose, a.Admission.Origin.WorkExecution.ContextKey)
	if err != nil || selected.Session == a.Admission.Session || selected.Revision != 2 {
		t.Fatal("A was not replaced by exact B", selected, err)
	}
	b, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", selected.ContextSourceRun)
	if err != nil {
		t.Fatal(err)
	}
	assertPerspectiveAdmission(t, a, b, selected)
	assertPerspectiveRetainedIndex(t, f, a, *b.Admission.SessionPreparation.Handoff.Preservation)
	assertPerspectiveAccounting(t, f, a, b)
	assertPerspectiveReviewCandidatesAndPublication(t, f)
	wire.mu.Lock()
	defer wire.mu.Unlock()
	if wire.calls["analysis"] != 2 || wire.calls["source"] != 5 || wire.calls["continuation"] != 2 || wire.calls["fix"] != 2 || wire.calls["review"] != 2 {
		t.Fatal("perspective repeated source/model effects", wire.calls)
	}
}

func assertPerspectiveReviewCandidatesAndPublication(t *testing.T, f *sessionFixture) {
	t.Helper()
	_, reviews := projectTokenManifests(t, f, f.bundle)
	if len(reviews) != 2 {
		t.Fatal("missing exact C1/C2 independent reviews", len(reviews))
	}
	first, second := reviews[0], reviews[1]
	if first.Admission.Session == second.Admission.Session || first.Admission.Origin.WorkExecution.WorkUnit == second.Admission.Origin.WorkExecution.WorkUnit || first.Admission.Review.Candidate == second.Admission.Review.Candidate {
		t.Fatal("new candidate reused prior review Session/evidence")
	}
	head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef)
	if content := developmentGit(t, f.target.GitRepository, "show", head+":resolved.txt"); content != "fixed perspective" {
		t.Fatal("publication did not contain genuine B correction", content)
	}
}

func assertPerspectiveAdmission(t *testing.T, a, b studio.RunManifest, selected flow.WorkContextSelection) {
	t.Helper()
	if b.Admission.Session != selected.Session || b.Admission.SessionSource == nil || b.Admission.Fix == nil || b.Admission.SessionPreparation == nil || !b.Admission.SessionPreparation.Fresh || b.Admission.Execution.Workspace != a.Admission.Execution.Workspace {
		t.Fatal("B lost isolated context or retained workspace", b.Admission)
	}
	if b.Admission.SessionPreparation.Handoff.Preservation == nil {
		t.Fatal("missing native preservation receipt")
	}
}

func assertPerspectiveAccounting(t *testing.T, f *sessionFixture, a, b studio.RunManifest) {
	t.Helper()
	before, after := projectRunBudget(t, f, a), projectRunBudget(t, f, b)
	if before.Identity != after.Identity || after.InputTokens < before.InputTokens || len(after.Unsettled) != len(before.Unsettled) || (after.ReasoningTokens == nil) != (before.ReasoningTokens == nil) || (after.CostMicros == nil) != (before.CostMicros == nil) {
		t.Fatal("perspective reset cumulative accounting", before, after)
	}
}

func assertPerspectiveRetainedIndex(t *testing.T, f *sessionFixture, a studio.RunManifest, p studio.WorkPreservation) {
	t.Helper()
	repository := f.server.handler.config.Development.GitRepository
	if content := developmentGit(t, repository, "show", p.IndexCommit+":staged.txt"); content != "index version" {
		t.Fatal("staged version lost", content)
	}
	if content := developmentGit(t, repository, "show", p.Commit+":staged.txt"); content != "working version" {
		t.Fatal("dirty version lost", content)
	}
	if content := developmentGit(t, repository, "show", p.Commit+":untracked.txt"); content != "retained untracked" {
		t.Fatal("untracked work lost", content)
	}
	if raw, err := os.ReadFile(filepath.Join(a.Admission.Execution.Workspace, "staged.txt")); err != nil || string(raw) != "working version\n" {
		t.Fatal("handoff rewrote live working content", err)
	}
}
