//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectStartRecoversMissingSessionHeadFromPreservedWork(t *testing.T) {
	for _, lostLedger := range []bool{false, true} {
		t.Run(map[bool]string{false: "head", true: "ledger"}[lostLedger], func(t *testing.T) { testProjectSessionRecovery(t, lostLedger) })
	}
}

func testProjectSessionRecovery(t *testing.T, lostLedger bool) {
	f, bundle, first := stoppedSessionRecoveryFixture(t)
	marker := filepath.Join(first.Admission.Execution.Workspace, "preserved-recovery.txt")
	if err := os.WriteFile(marker, []byte("retained code, not a fresh checkout\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := projectRunBudget(t, f, first)
	var checkpoints int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE workflow_id=?`, first.Admission.Origin.WorkExecution.WorkflowRun).Scan(&checkpoints); err != nil {
		t.Fatal(err)
	}
	removeSessionHistoryForRecovery(t, f, first, lostLedger)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER pause_successor`); err != nil {
		t.Fatal(err)
	}
	target := flow.ExecutionTarget{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID}
	command := sessionStartCommand(t, f.server, target, "resume-session-only-loss")
	f.api(t, "/api/execution/control/start", localExecutionStartCommand{Project: target.Project, Kind: flow.TargetTask, Goal: target.Goal, Task: target.Task, CommandID: command.CommandID, Mode: command.Mode, ExpectedHoldGeneration: command.ExpectedHoldGeneration, ExpectedScopeRevision: command.ExpectedScopeRevision, ExpectedGraphs: command.ExpectedGraphs, PreviewDigest: command.PreviewDigest, Reason: command.Reason}, nil)
	waitProductCompletion(t, f, bundle)
	next := assertRecoveredSessionLineage(t, f, bundle, first, lostLedger)
	assertRecoveredSessionWork(t, f, first, next, marker, before, checkpoints)
}

func stoppedSessionRecoveryFixture(t *testing.T) (*sessionFixture, flow.GoalBundle, studio.RunManifest) {
	t.Helper()
	var assessments atomic.Int32
	f := productPipelineFixture(t, func(r budgetplan.Request) budgetplan.Assessment {
		a := projectAssessment(r, 1000)
		if strings.Contains(string(r.Observation.Evidence), "development.implement") {
			switch assessments.Add(1) {
			case 1:
				return projectAssessment(r, 4)
			case 2:
				a.State, a.Remaining, a.Margin = "recovery_required", nil, 0
				a.Correction, a.Recovery = "Continue from retained code.", "Reopen the retained Session."
			}
		}
		return a
	})
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER pause_successor BEFORE INSERT ON flow_executions WHEN EXISTS(SELECT 1 FROM flow_executions prior WHERE prior.project=NEW.project AND prior.workflow_id=NEW.workflow_id AND prior.work_unit=NEW.work_unit) BEGIN SELECT RAISE(ABORT,'hold successor for explicit recovery'); END`); err != nil {
		t.Fatal(err)
	}
	bundle := registerBudgetTask(t, f)
	first := waitSessionRecoverySource(t, f, bundle)
	target := flow.ExecutionTarget{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID}
	f.api(t, "/api/execution/control/stop", localExecutionStopCommand{Project: target.Project, Kind: flow.TargetTask, Goal: target.Goal, Task: target.Task, CommandID: "stop-before-session-loss", Reason: "preserve work"}, nil)
	return f, bundle, first
}

func removeSessionHistoryForRecovery(t *testing.T, f *sessionFixture, first studio.RunManifest, lostLedger bool) {
	t.Helper()
	if _, err := f.server.runtime.database.Exec(`DELETE FROM studio_session_heads WHERE session_id=?`, first.Admission.Session); err != nil {
		t.Fatal(err)
	}
	if lostLedger {
		// Isolated corruption injection: production never deletes its ledger.
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER studio_session_ledger_no_delete`); err != nil {
			t.Fatal(err)
		}
		if _, err := f.server.runtime.database.Exec(`DELETE FROM studio_session_ledger WHERE session_id=?`, first.Admission.Session); err != nil {
			t.Fatal(err)
		}
	}
	q := first.Admission.Origin.WorkExecution
	if _, ready, err := f.server.development.currentSessionRecovery(t.Context(), "project", flow.ExecutionTargetRun{Run: q.RunID, WorkflowRun: q.WorkflowRun}); err != nil || !ready {
		t.Fatal("missing head discarded retained work", ready, err)
	}
	current, err := f.server.runtime.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	if ready, err := f.server.development.completionContinuationReady(t.Context(), current, first); err != nil || !ready {
		t.Fatal("completion recovery discarded retained work", ready, err)
	}
}

func assertRecoveredSessionLineage(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, first studio.RunManifest, lostLedger bool) studio.RunManifest {
	t.Helper()
	q := first.Admission.Origin.WorkExecution
	authors, _ := projectTokenManifests(t, f, bundle)
	if len(authors) != 2 {
		t.Fatal("missing resumed attempt", len(authors))
	}
	next := authors[0]
	if next.ID == first.ID {
		next = authors[1]
	}
	if next.Admission.Session != first.Admission.Session || next.Admission.Origin.WorkExecution.WorkflowRun != q.WorkflowRun || next.Admission.Execution.Workspace != first.Admission.Execution.Workspace || next.Admission.Budget.PreviousRun != first.ID {
		t.Fatal("Session-only recovery changed work lineage", next.Admission)
	}
	wantReason := "session_head_restored_from_source_ledger"
	if lostLedger {
		wantReason = "session_context_unavailable_rebuilt_from_retained_work"
	}
	if (next.Admission.SessionSource == nil) != lostLedger || next.Admission.SessionRecoveryReason != wantReason {
		t.Fatal("missing explicit Session recovery evidence", next.Admission)
	}
	if lostLedger {
		assertRebuiltSessionWire(t, f, next, wantReason, q.RunID)
	}
	return next
}

func assertRebuiltSessionWire(t *testing.T, f *sessionFixture, next studio.RunManifest, reason, source string) {
	t.Helper()
	evidence, err := f.server.runtime.agents.store.DispatchEvidence(t.Context(), next.Admission.Lane, next.ID, string(next.ID)+"-inv-1-http")
	if err != nil || evidence.Invocation == nil {
		t.Fatal("reconstructed request unavailable", err)
	}
	wire, err := json.Marshal(evidence.Invocation.Request)
	if err != nil || !strings.Contains(string(wire), reason) || !strings.Contains(string(wire), source) {
		t.Fatal("actual request omitted reconstructed source evidence", err)
	}
}

func assertRecoveredSessionWork(t *testing.T, f *sessionFixture, first, next studio.RunManifest, marker string, before studio.BudgetSummary, checkpoints int) {
	t.Helper()
	q := first.Admission.Origin.WorkExecution
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "retained code, not a fresh checkout\n" {
		t.Fatal("preserved code lost", err)
	}
	after := projectRunBudget(t, f, next)
	if before.InvocationMeterTotal("input").Value == nil || after.InvocationMeterTotal("input").Value == nil || *after.InvocationMeterTotal("input").Value < *before.InvocationMeterTotal("input").Value {
		t.Fatal("cumulative usage reset", before, after)
	}
	var oldCheckpoints int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE workflow_id=? AND source_execution=?`, q.WorkflowRun, q.RunID).Scan(&oldCheckpoints); err != nil || oldCheckpoints != 0 {
		t.Fatal("recovery fabricated source completion", oldCheckpoints, checkpoints, err)
	}
}

func waitSessionRecoverySource(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) studio.RunManifest {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		authors, _ := projectTokenManifests(t, f, bundle)
		if len(authors) == 1 {
			m := authors[0]
			var terminal int
			if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_loops WHERE run_id=? AND state='terminal'`, m.ID).Scan(&terminal); err != nil {
				t.Fatal(err)
			}
			var settled int
			if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_execution_records WHERE id=? AND state IN ('failed','suspended')`, m.Admission.Origin.WorkExecution.RunID).Scan(&settled); err != nil {
				t.Fatal(err)
			}
			if terminal == 1 && settled == 1 {
				return m
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("source did not settle before recovery", f.server.development.observe())
	return studio.RunManifest{}
}
