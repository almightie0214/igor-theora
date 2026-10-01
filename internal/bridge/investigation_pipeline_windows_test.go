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

func TestInvestigationProductContinuation(t *testing.T) {
	for _, reason := range []string{"cannot interpret the supplied requirement", "the supplied evidence appears contradictory"} {
		t.Run(reason, func(t *testing.T) { testInvestigationProduct(t, reason, "") })
	}
}

func TestInvestigationProductionReceiptTakeover(t *testing.T) {
	for _, fault := range []string{"tool-receipt", "analysis-result", "continuation-result", "finalize-receipt"} {
		t.Run(fault, func(t *testing.T) { testInvestigationProduct(t, "cannot interpret the supplied requirement", fault) })
	}
}

func TestInvestigationProductionCorrection(t *testing.T) {
	for _, correction := range []string{"invalid-submission", "tool-failure", "investigation-stop", "observe", "stale-owner"} {
		t.Run(correction, func(t *testing.T) {
			testInvestigationProduct(t, "cannot interpret the supplied requirement", "", correction)
		})
	}
}

func testInvestigationProduct(t *testing.T, reason, fault string, corrections ...string) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	grantInvestigationRead(t, f)
	calls := map[string]int{}
	correction := ""
	if len(corrections) != 0 {
		correction = corrections[0]
	}
	calls["expected-analysis"] = 2
	if correction != "" {
		calls["expected-analysis"] = 3
	}
	worker := investigationWorker(t, f, reason, correction, calls)
	model := httptest.NewServer(projectBudgetModel(t, worker, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	installInvestigationFault(t, f, fault)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	var takeover investigationTakeover
	if fault != "" {
		takeover = restartInvestigationAtReceipt(t, f, fault, model)
	}
	deadline := time.Now().Add(3 * time.Minute)
	observationChanged := false
	for time.Now().Before(deadline) {
		if !observationChanged {
			observationChanged = wakeInvestigationFixture(t, f, correction)
		}
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[f.bundle.Tasks[0].ID] == flow.TaskSucceeded {
			assertInvestigationCompletion(t, f, calls, correction, takeover)
			return
		}
		for _, node := range state.Units {
			if node.RunState == "suspended" && node.LatestRun != "" {
				detail, _ := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", f.bundle.ID, node.LatestRun)
				if strings.Contains(string(detail.Run.WorkUnit), "/investigation/") && detail.Reason == "runtime_source_missing" {
					assertInvestigationRuntimeSource(t, f, node.LatestRun)
				}
				if detail.Reason == "admission_failed" {
					t.Fatalf("admission: %+v", f.server.development.observe())
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	items, _ := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
	t.Logf("investigations %+v", items)
	state, _ := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	for id, n := range state.Units {
		detail, _ := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", f.bundle.ID, n.LatestRun)
		t.Logf("%s %+v %+v", id, n, detail)
	}
	t.Fatal("investigation did not continue to actual publication")
}

func investigationWorker(t *testing.T, f *sessionFixture, reason, correction string, calls map[string]int) http.HandlerFunc {
	var mu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var request investigationWireRequest
		if json.Unmarshal(raw, &request) != nil {
			t.Error("invalid wire request")
			return
		}
		// Studio's context control is shared by every role, not a role capability.
		request.Tools = slices.DeleteFunc(request.Tools, func(tool struct{ Name string }) bool {
			return tool.Name == "context_update"
		})
		items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
		if err != nil {
			t.Error(err)
			return
		}
		if investigationAnalysisRequest(request) {
			source := assertInvestigationSourceBriefing(t, raw, items)
			serveInvestigationAnalysis(t, f, w, items, correction, source, calls, &mu)
			return
		}
		write := false
		for _, tool := range request.Tools {
			write = write || tool.Name == "workspace_write"
		}
		if !write {
			fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed exact candidate","verdict":"pass","findings":[]}`, "", ""))
			return
		}
		phase := "source"
		if len(items) == 1 && items[0].Decision != nil && items[0].Decision.Resumed {
			phase = "continuation"
		}
		mu.Lock()
		calls[phase]++
		count := calls[phase]
		mu.Unlock()
		serveInvestigationWork(t, w, raw, phase, reason, count)
	}
}

type investigationWireRequest struct{ Tools []struct{ Name string } }

func investigationAnalysisRequest(request investigationWireRequest) bool {
	return len(request.Tools) == 0 || len(request.Tools) == 1 && request.Tools[0].Name == "source_read"
}

func serveInvestigationAnalysis(t *testing.T, f *sessionFixture, w http.ResponseWriter, items []flow.InvestigationQuery, correction string, source studio.ExecutionEvidenceReference, calls map[string]int, mu *sync.Mutex) {
	mu.Lock()
	calls["analysis"]++
	analysisCall := calls["analysis"]
	mu.Unlock()
	if correction == "" && analysisCall == 1 {
		args, _ := json.Marshal(map[string]any{"source": source.Reference, "offset": 0, "limit": min(source.Size, studio.MaxProjectSourceReadBytes)})
		fmt.Fprint(w, developmentStream("", "source_read", string(args)))
		return
	}
	if serveInvestigationCorrection(w, analysisCall, correction) {
		return
	}
	action := "continue_work"
	if correction == "observe" && analysisCall == 2 {
		action = "observe"
	}
	if correction == "stale-owner" && analysisCall == 2 {
		mutateInvestigationSourceWorkspace(t, f, items)
	}
	serveInvestigationPlan(t, f, w, items, action)
}

func mutateInvestigationSourceWorkspace(t *testing.T, f *sessionFixture, items []flow.InvestigationQuery) {
	t.Helper()
	if len(items) != 1 {
		t.Fatal("missing source investigation", items)
	}
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", items[0].Source.Run)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(workspace.Path, "owner-evidence-changed.txt"), []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func serveInvestigationCorrection(w http.ResponseWriter, call int, correction string) bool {
	if correction == "investigation-stop" && call == 2 {
		body, _ := json.Marshal(studio.LoopOutput{Contract: "repair_proposal", Summary: "waiting for an owner observation", Stop: &studio.WorkStop{Reason: "the investigation needs a new owner observation", Completed: []string{"read original input"}, Remaining: []string{"reassess the same evidence after owner change"}, Evidence: []string{"original specification"}, ResumeCondition: "owner observation changes", NextAction: "request owner re-observation"}})
		fmt.Fprint(w, developmentStream(string(body), "", ""))
		return true
	}
	if correction == "invalid-submission" && call == 2 {
		fmt.Fprint(w, developmentStream(`{"contract":"repair_proposal","summary":"bad draft","action":"run_sql","investigation":{}}`, "", ""))
		return true
	}
	if call == 1 || (correction == "tool-failure" && call == 2) {
		source := "input:specification"
		if correction == "tool-failure" && call == 1 {
			source = "input:missing"
		}
		args, _ := json.Marshal(map[string]any{"source": source, "offset": 0, "limit": 32768})
		fmt.Fprint(w, developmentStream("", "source_read", string(args)))
		return true
	}
	return false
}

func serveInvestigationPlan(t *testing.T, f *sessionFixture, w http.ResponseWriter, items []flow.InvestigationQuery, action string) {
	if len(items) != 1 || items[0].Analysis == nil {
		t.Error("missing investigation")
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
	revision := m.Admission.Origin.WorkExecution.WorkflowRun
	var inputs map[string]flow.ArtifactBinding
	_ = json.Unmarshal(m.Admission.Origin.WorkExecution.Inputs, &inputs)
	plan := flow.InvestigationPlan{Source: item.Source.Run, ResultDigest: item.Source.ResultDigest, ExpectedWorkflowRun: revision, Guidance: "Use the supplied specification; preserve partial.txt and write resolved.txt", ResumeCondition: flow.InvestigationResumeCondition{Input: "specification", Digest: m.Admission.Origin.WorkExecution.Material.Inputs["specification"].Digest}, Evidence: []string{inputs["specification"].ID}}
	body, _ := json.Marshal(map[string]any{"contract": "repair_proposal", "summary": "original evidence is sufficient", "action": action, "investigation": plan})
	fmt.Fprint(w, developmentStream(string(body), "", ""))
}

func serveInvestigationWork(t *testing.T, w http.ResponseWriter, raw []byte, phase, reason string, count int) {
	if count == 1 {
		path := "partial.txt"
		if phase == "continuation" {
			path = "resolved.txt"
			if !strings.Contains(string(raw), "preserve partial.txt") {
				t.Error("accepted guidance absent")
			}
		}
		args, _ := json.Marshal(map[string]string{"path": path, "content": "retained work\n"})
		fmt.Fprint(w, developmentStream("", "workspace_write", string(args)))
		return
	}
	output := studio.LoopOutput{Contract: "implementation_result", Summary: "completed scoped work"}
	if phase == "source" {
		output.Stop = &studio.WorkStop{Reason: reason, Completed: []string{"partial work"}, Remaining: []string{"finish scoped work"}, Evidence: []string{"supplied specification"}, ResumeCondition: "clarify how to use the original evidence", NextAction: "investigate the interpretation"}
	}
	body, _ := json.Marshal(output)
	fmt.Fprint(w, developmentStream(string(body), "", ""))
}
