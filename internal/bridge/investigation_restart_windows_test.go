//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type investigationTakeover struct {
	Fault    string
	Run      string
	Workflow string
	Work     flow.WorkID
	AgentRun studio.AgentRunID
	Result   []byte
}

func grantInvestigationRead(t *testing.T, f *sessionFixture) {
	t.Helper()
	current, err := f.server.runtime.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	for i := range current.Registry.Agents {
		a := &current.Registry.Agents[i]
		if a.Role != crew.RoleConductor {
			continue
		}
		a.Tools.ToolCatalog = append(a.Tools.ToolCatalog, "source.read")
		a.Tools.Authority.Agent = append(a.Tools.Authority.Agent, "source.read")
		a.Tools.Scopes.Project = append(a.Tools.Scopes.Project, "source.read")
		a.Tools.Scopes.RoomVisibility = append(a.Tools.Scopes.RoomVisibility, "source.read")
		a.Tools.Scopes.Origin = append(a.Tools.Scopes.Origin, "source.read")
		a.Tools.Scopes.ActiveCapabilities = append(a.Tools.Scopes.ActiveCapabilities, "source.read")
	}
	if _, err = f.server.runtime.root.crew.Publish(t.Context(), crew.PublishCommand{Project: current.Project, Command: "investigation-read", ExpectedRevision: current.Revision, Registry: current.Registry, Routes: current.Routes, Contracts: current.Contracts}); err != nil {
		t.Fatal(err)
	}
}

func installInvestigationFault(t *testing.T, f *sessionFixture, fault string) {
	t.Helper()
	var trigger string
	switch fault {
	case "":
		return
	case "tool-receipt":
		trigger = `CREATE TRIGGER investigation_fault BEFORE UPDATE OF state ON flow_execution_operations WHEN OLD.operation_id LIKE 'file-%' AND NEW.state='settled' BEGIN SELECT RAISE(ABORT,'lost Tool settlement'); END`
	case "analysis-result":
		trigger = `CREATE TRIGGER investigation_fault BEFORE INSERT ON flow_work_results WHEN NEW.decision_reason='result_accepted' AND EXISTS(SELECT 1 FROM flow_executions e WHERE e.project=NEW.project AND e.id=NEW.execution_id AND e.work_unit LIKE '%/investigation/%') BEGIN SELECT RAISE(ABORT,'lost analysis result'); END`
	case "continuation-result":
		trigger = `CREATE TRIGGER investigation_fault BEFORE INSERT ON flow_development_handoffs BEGIN SELECT RAISE(ABORT,'lost continuation submission'); END`
	case "finalize-receipt":
		trigger = `CREATE TRIGGER investigation_fault BEFORE UPDATE OF state ON flow_execution_operations WHEN OLD.operation_id='finalize' AND NEW.state='settled' BEGIN SELECT RAISE(ABORT,'lost finalization settlement'); END`
	default:
		t.Fatal("unknown fault", fault)
	}
	if _, err := f.server.runtime.database.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if fault == "tool-receipt" || fault == "finalize-receipt" {
		if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER investigation_result_fault BEFORE INSERT ON flow_work_results WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.state!='settled') BEGIN SELECT RAISE(ABORT,'crash before Flow result settlement'); END`); err != nil {
			t.Fatal(err)
		}
	}
}

func restartInvestigationAtReceipt(t *testing.T, f *sessionFixture, fault string, model *httptest.Server) investigationTakeover {
	t.Helper()
	saved := awaitInvestigationReceipt(t, f, fault)
	// The injected crash is one-shot. awaitInvestigationReceipt requires the old
	// dispatcher to be idle, so remove the fault from the still-open database
	// before starting the replacement API. Otherwise the replacement session can
	// reclaim and replay the durable owner result before this test gets a chance to
	// drop the trigger, faulting the same Flow settlement a second time.
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER investigation_fault`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER IF EXISTS investigation_result_fault`); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	var peer bytes.Buffer
	api := f.session.API
	api.MaestroSession = &peer
	var err error
	f.server, f.token, err = StartLocalAPI(context.Background(), f.config, api)
	if err != nil {
		t.Fatal(err)
	}
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	return saved
}

func assertInvestigationTakeover(t *testing.T, f *sessionFixture, saved investigationTakeover) {
	t.Helper()
	var state string
	if err := f.server.runtime.database.QueryRow(`SELECT state FROM flow_execution_records WHERE project='project' AND id=?`, saved.Run).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state == "running" || !hasReplacementExecution(t, f.server.runtime.database, flow.ExecutionRequest{Project: "project", RunID: saved.Run, WorkflowRun: saved.Workflow, WorkUnit: saved.Work}) {
		t.Fatalf("old execution reactivated or replacement missing: %+v state=%s", saved, state)
	}
	if len(saved.Result) != 0 {
		var result []byte
		if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, saved.AgentRun).Scan(&result); err != nil || !bytes.Equal(result, saved.Result) {
			t.Fatal("owner result/usage rewritten", err)
		}
	}
	if saved.Fault == "tool-receipt" {
		var reason string
		if err := f.server.runtime.database.QueryRow(`SELECT json_extract(result,'$.Reason') FROM flow_execution_records WHERE id=?`, saved.Run).Scan(&reason); err != nil || reason != "work_blocked" {
			t.Fatal("source stop not preserved", reason, err)
		}
	}
	if saved.Fault == "tool-receipt" || saved.Fault == "finalize-receipt" {
		assertInvestigationReconciliationOrder(t, f, saved)
	}
}

func assertInvestigationReconciliationOrder(t *testing.T, f *sessionFixture, saved investigationTakeover) {
	t.Helper()
	var confirmation, claim int64
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Operation.ID') IS NOT NULL AND json_extract(evidence,'$.Receipt') IS NOT NULL`, saved.Run).Scan(&confirmation); err != nil {
		t.Fatal("missing exact owner reconciliation receipt", err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.RunID')=?`, saved.Run, saved.Run).Scan(&claim); err != nil {
		t.Fatal("missing takeover claim", err)
	}
	if confirmation <= claim {
		t.Fatal("receipt preceded original execution admission", confirmation, claim)
	}
}

func assertInvestigationProduct(t *testing.T, f *sessionFixture, calls map[string]int) {
	t.Helper()
	items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
	if err != nil || len(items) != 1 || items[0].Decision == nil || !items[0].Decision.Resumed {
		t.Fatal(items, err)
	}
	item := items[0]
	before, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", item.Source.Run)
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", item.Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	continuation := investigationContinuationRun(t, state, item.Source)
	after, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", continuation)
	if err != nil {
		t.Fatal(err)
	}
	assertInvestigationContinuity(t, before, after)
	assertInvestigationFiles(t, f, after.Admission.Execution.Workspace)
	assertInvestigationModelCounts(t, calls)
	if state.Tasks[item.Source.Task] != flow.TaskSucceeded {
		t.Fatal("original work not succeeded")
	}
}

func assertInvestigationContinuity(t *testing.T, before, after studio.RunManifest) {
	t.Helper()
	if before.Admission.Lane != after.Admission.Lane || before.Admission.CrewDigest != after.Admission.CrewDigest || before.Admission.Execution.Workspace != after.Admission.Execution.Workspace || after.Admission.Budget.PreviousRun != before.ID {
		t.Fatal("source lineage lost")
	}
	if before.Admission.Session != after.Admission.Session || after.Admission.SessionSource == nil || after.Admission.SessionSource.Run != before.ID {
		t.Fatal("source Session continuity lost")
	}
}

func investigationContinuationRun(t *testing.T, state flow.RuntimeQuery, source flow.InvestigationSource) string {
	t.Helper()
	for _, task := range state.Snapshot.Bundle.Tasks {
		if task.ID != source.Task {
			continue
		}
		for _, unit := range task.Workflow.Units {
			continuation := unit.InvestigationContinuation
			if continuation != nil && unit.SourceWork == source.WorkUnit && continuation.SourceRun == source.Run {
				if continuation.SourceResultDigest != source.ResultDigest || state.Units[unit.ID].LatestRun == "" {
					t.Fatal("continuation source result or execution missing")
				}
				return state.Units[unit.ID].LatestRun
			}
		}
	}
	t.Fatal("registered source continuation missing")
	return ""
}

func awaitInvestigationReceipt(t *testing.T, f *sessionFixture, fault string) investigationTakeover {
	var saved investigationTakeover
	deadline := time.Now().Add(35 * time.Second)
	for time.Now().Before(deadline) {
		var run string
		queries := map[string]string{
			"tool-receipt":        `SELECT run_id FROM flow_execution_operations WHERE operation_id LIKE 'file-%' AND state!='settled' LIMIT 1`,
			"analysis-result":     `SELECT id FROM flow_execution_records WHERE work_unit LIKE '%/investigation/%' AND state!='succeeded' LIMIT 1`,
			"continuation-result": `SELECT source_work_execution FROM studio_implementation_submissions LIMIT 1`,
			"finalize-receipt":    `SELECT o.run_id FROM flow_execution_operations o JOIN studio_implementation_finalizations f ON f.finalization_run=o.run_id AND f.state='completed' WHERE o.operation_id='finalize' AND o.state!='settled' LIMIT 1`,
		}
		_ = f.server.runtime.database.QueryRow(queries[fault]).Scan(&run)
		if run != "" && f.server.development.observe().Active == 0 {
			if err := f.server.runtime.database.QueryRow(`SELECT id,workflow_id,work_unit FROM flow_execution_records WHERE project='project' AND id=?`, run).Scan(&saved.Run, &saved.Workflow, &saved.Work); err != nil {
				t.Fatal(err)
			}
			m, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", run)
			if err == nil {
				saved.AgentRun = m.ID
				_ = f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&saved.Result)
			}
			if fault == "analysis-result" && len(saved.Result) == 0 {
				saved = investigationTakeover{}
				time.Sleep(25 * time.Millisecond)
				continue
			}
			if fault == "tool-receipt" {
				var count int
				if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, saved.AgentRun).Scan(&count); err != nil || count == 0 {
					saved = investigationTakeover{}
					time.Sleep(25 * time.Millisecond)
					continue
				}
				saved.Result = nil // Remaining work is expected to advance after this Tool.
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if saved.Run == "" {
		t.Fatalf("owner receipt boundary not reached: %s %+v", fault, f.server.development.observe())
	}
	saved.Fault = fault
	return saved
}

func assertInvestigationFiles(t *testing.T, f *sessionFixture, workspace string) {
	for _, name := range []string{"partial.txt", "resolved.txt"} {
		raw, err := os.ReadFile(filepath.Join(workspace, name))
		if err != nil || string(raw) != "retained work\n" {
			t.Fatal(name, string(raw), err)
		}
		head := strings.TrimSpace(developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef))
		if !strings.Contains(developmentGit(t, f.target.GitRepository, "show", head+":"+name), "retained work") {
			t.Fatal("target missing", name)
		}
	}
}

func assertInvestigationModelCounts(t *testing.T, calls map[string]int) {
	if calls["source"] != 2 || calls["continuation"] != 2 {
		t.Fatal("model repeated", calls)
	}
	if calls["analysis"] != calls["expected-analysis"] {
		t.Fatal("analysis model repeated", calls)
	}
}

func wakeInvestigationFixture(t *testing.T, f *sessionFixture, kind string) bool {
	t.Helper()
	if kind != "observe" && kind != "investigation-stop" {
		return false
	}
	items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		return false
	}
	item := items[0]
	if kind == "observe" && (item.Decision == nil || item.Decision.Action != "observe") {
		return false
	}
	if kind == "investigation-stop" && item.Wait == nil {
		return false
	}
	if item.WakeReady {
		t.Fatal("wait woke without a changed observation")
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", item.Source.Goal)
	if err != nil || state.Snapshot.Units[item.Source.WorkUnit].State != flow.WorkParked {
		t.Fatal("source resumed during investigation wait", err)
	}
	var current flow.ExecutionControlQuery
	f.api(t, "/api/flow/control/query", localQuery{Project: "project"}, &current)
	c := flow.SetExecutionPausedCommand{Project: "project", CommandID: "investigation-observe-pause", ExpectedRevision: current.Control.Revision, ExpectedScopeRevision: current.ScopeRevision, Paused: true, Reason: "fixture owner observation changed"}
	var receipt flow.ExecutionControlReceipt
	f.api(t, "/api/flow/control", c, &receipt)
	c.CommandID, c.ExpectedRevision, c.Paused = "investigation-observe-unpause", receipt.Revision, false
	f.api(t, "/api/flow/control", c, nil)
	return true
}
