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
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Historical corruption is injected only in this isolated fixture. No product
// repair writes a missing Tool receipt or changes the old Investigation result.
func TestExplicitTaskStartAfterHistoricalInvestigationSourceGap(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	grantInvestigationRead(t, f)
	var resumed atomic.Bool
	var sourceCalls, resumedCalls, analysisCalls atomic.Int32
	worker := historicalSourceGapWorker(t, f, &resumed, &sourceCalls, &resumedCalls, &analysisCalls)
	model := httptest.NewServer(projectBudgetModel(t, worker, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	item := waitHistoricalSourceGap(t, f)
	before := historicalGapOutcome(t, f, item)
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", item.Source.Run)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", item.Run)
	if err != nil {
		t.Fatal(err)
	}
	assertHistoricalToolGap(t, f, analysis.ID)
	workspace, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(workspace.Path, "partial.txt")
	retained, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.server.runtime.database.Exec(`DROP TRIGGER historical_missing_receipt`); err != nil {
		t.Fatal(err)
	}
	resumed.Store(true)
	target := flow.ExecutionTarget{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}
	command := sessionStartCommand(t, f.server, target, "recover-parent-after-analysis-gap")
	f.api(t, "/api/execution/control/start", localExecutionStartCommand{Project: target.Project, Kind: flow.TargetTask, Goal: target.Goal, Task: target.Task, CommandID: command.CommandID, Mode: command.Mode, ExpectedHoldGeneration: command.ExpectedHoldGeneration, ExpectedScopeRevision: command.ExpectedScopeRevision, ExpectedGraphs: command.ExpectedGraphs, PreviewDigest: command.PreviewDigest, Reason: command.Reason}, nil)
	waitHistoricalGapCompletion(t, f)
	after, err := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", f.bundle.ID, item.Run)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("historical analysis result changed", err)
	}
	assertHistoricalToolGap(t, f, analysis.ID)
	assertParentRecoveryWorkspace(t, f, item.Source.WorkUnit, manifest)
	current, err := os.ReadFile(marker)
	if err != nil || !bytes.Equal(retained, current) {
		t.Fatal("retained work changed", err)
	}
	if analysisCalls.Load() != 1 || resumedCalls.Load() != 2 {
		t.Fatal("unexpected replay or continuation", analysisCalls.Load(), resumedCalls.Load())
	}
}

func historicalGapOutcome(t *testing.T, f *sessionFixture, item flow.InvestigationQuery) flow.RunDetail {
	t.Helper()
	out, err := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", f.bundle.ID, item.Run)
	if err != nil || out.Reason != "runtime_source_missing" || out.EffectState != "settled" || item.Decision != nil || item.AnalysisLimitReached {
		t.Fatal("fixture is not an uncapped, undecided, settled historical gap", item, out, err)
	}
	return out
}

func assertParentRecoveryWorkspace(t *testing.T, f *sessionFixture, work flow.WorkID, original studio.RunManifest) {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", state.Units[work].LatestRun)
	if err != nil || next.ID == original.ID || next.Admission.Session != original.Admission.Session || next.Admission.Execution.Workspace != original.Admission.Execution.Workspace {
		t.Fatal("recovery did not retain original Session and workspace", err)
	}
}

func assertHistoricalToolGap(t *testing.T, f *sessionFixture, run studio.AgentRunID) {
	t.Helper()
	var calls int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, run).Scan(&calls); err != nil || calls != 0 {
		t.Fatal("historical missing receipt was fabricated", calls, err)
	}
}

func waitHistoricalGapCompletion(t *testing.T, f *sessionFixture) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[f.bundle.Tasks[0].ID] == flow.TaskSucceeded {
			return
		}
		// The retained old runner error describes the historical missing receipt.
		// Judge recovery by its current Task outcome, not that old observation.
		time.Sleep(100 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("existing parent Task recovery did not complete")
}

func waitHistoricalSourceGap(t *testing.T, f *sessionFixture) flow.InvestigationQuery {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 1 && items[0].Run != "" && items[0].State == flow.WorkParked {
			return items[0]
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("historical source gap did not reach a settled parked analysis")
	return flow.InvestigationQuery{}
}

func historicalSourceGapWorker(t *testing.T, f *sessionFixture, resumed *atomic.Bool, sourceCalls, resumedCalls, analysisCalls *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var request investigationWireRequest
		if err = json.Unmarshal(raw, &request); err != nil {
			t.Error(err)
			return
		}
		request.Tools = slices.DeleteFunc(request.Tools, func(tool struct{ Name string }) bool { return tool.Name == "context_update" })
		if investigationAnalysisRequest(request) {
			if analysisCalls.Add(1) != 1 {
				t.Error("historical analysis unexpectedly redispatched")
				return
			}
			items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
			if err != nil {
				t.Error(err)
				return
			}
			source := assertInvestigationSourceBriefing(t, raw, items)
			// Simulate the pre-fix early failure path: failed result was consumed
			// but no Tool intent/receipt existed. The fixture has one active reader.
			if _, err = f.server.runtime.database.Exec(`CREATE TRIGGER historical_missing_receipt BEFORE INSERT ON studio_tool_calls BEGIN SELECT RAISE(IGNORE); END`); err != nil {
				t.Error(err)
				return
			}
			args, _ := json.Marshal(map[string]any{"source": source.Reference, "offset": 0, "limit": source.Size + 1000})
			fmt.Fprint(w, developmentStream("", "source_read", string(args)))
			return
		}
		write := slices.ContainsFunc(request.Tools, func(tool struct{ Name string }) bool { return tool.Name == "workspace_write" })
		if !write {
			fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed exact candidate","verdict":"pass","findings":[]}`, "", ""))
			return
		}
		count, path := sourceCalls.Add(1), "partial.txt"
		if resumed.Load() {
			count, path = resumedCalls.Add(1), "resolved.txt"
		}
		if count == 1 {
			args, _ := json.Marshal(map[string]string{"path": path, "content": "retained work\n"})
			fmt.Fprint(w, developmentStream("", "workspace_write", string(args)))
			return
		}
		output := studio.LoopOutput{Contract: "implementation_result", Summary: "completed retained work", SubmittedPaths: []string{"partial.txt", "resolved.txt"}}
		if !resumed.Load() {
			output.SubmittedPaths = nil
			output.Stop = &studio.WorkStop{Reason: "cannot interpret original evidence", Completed: []string{"partial work"}, Remaining: []string{"finish scoped work"}, Evidence: []string{"original specification"}, ResumeCondition: "clarify original evidence", NextAction: "investigate interpretation"}
		}
		if strings.Contains(string(raw), `"revised_artifact"`) {
			output.Contract = "revised_artifact"
		}
		body, _ := json.Marshal(output)
		fmt.Fprint(w, developmentStream(string(body), "", ""))
	}
}
