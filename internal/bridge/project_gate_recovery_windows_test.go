//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectGateProductionReceiptTakeover(t *testing.T) {
	f := productPipelineFixture(t)
	for _, fault := range []string{
		`CREATE TRIGGER gate_receipt_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='gate' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'crash after Gate owner receipt'); END`,
		`CREATE TRIGGER gate_result_fault BEFORE UPDATE OF result ON flow_runs
WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=OLD.id AND o.operation_id='gate' AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'crash before Gate Flow result'); END`,
	} {
		if _, err := f.server.runtime.database.Exec(fault); err != nil {
			t.Fatal(err)
		}
	}
	registerGateRecoveryTask(t, f)
	old := waitProductGateReceipt(t, f)
	if old.Observed.Receipt.Outcome != studio.StructuralGatePass || old.Observed.Cancelled || len(old.Source.Result) != 0 {
		t.Fatal("did not stop between successful owner receipt and Flow result", old)
	}
	raw, err := os.ReadFile(old.Observed.Reference.Path)
	if err != nil {
		t.Fatal(err)
	}
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	var artifacts int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, old.Source.Request.RunID).Scan(&artifacts); err != nil || artifacts != 0 {
		t.Fatal("Gate result was already accepted before crash", artifacts, err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	// The retained faults block admission during transport rebinding. Removing
	// fault injection does not write a successful operation or result receipt.
	reopenProductGateFixture(t, f)
	for _, fault := range []string{"gate_receipt_fault", "gate_result_fault"} {
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER ` + fault); err != nil {
			t.Fatal(err)
		}
	}
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	awaitProductGateTakeoverClaim(t, f, old)
	waitProductCompletion(t, f, f.bundle)
	assertProductGateTakeover(t, f, old, raw)
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
	t.Log("normal reopen/wake reconciled the original Gate receipt before same-Run takeover; build/check, approval, candidate and prior work evidence remained unchanged")
}

func awaitProductGateTakeoverClaim(t *testing.T, f *sessionFixture, old productGateRun) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", old.Source.Request.RunID, "gate")
		if err != nil {
			t.Fatal(err)
		}
		if current.CurrentEpoch > old.Source.Request.Epoch && current.CurrentClaimToken != old.Source.Request.ClaimToken {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("normal wake did not admit the original Gate Run after receipt confirmation")
}

func registerGateRecoveryTask(t *testing.T, f *sessionFixture) {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("74", 32), Title: "Gate recovery", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "write a unique source record"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "gate-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "production Gate recovery"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "gate-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	if len(list.Goals) != 1 || len(list.Goals[0].Bundle.Tasks) != 1 {
		t.Fatal("ordinary authoring did not produce exactly one Task", list)
	}
	f.bundle = list.Goals[0].Bundle
}

func reopenProductGateFixture(t *testing.T, f *sessionFixture) {
	t.Helper()
	var err error
	f.server, f.token, err = StartLocalAPI(context.Background(), f.config, f.session.API)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(projectBudgetModel(t, f.model, nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

type productGateRun struct {
	Source   flow.ExecutionOperationSource
	Command  studio.GateOperationCommand
	Observed studio.GateOperationObservation
}

func currentProductGate(t *testing.T, f *sessionFixture) (productGateRun, bool) {
	t.Helper()
	var out productGateRun
	run := productStageRun(t, f, flow.DevelopmentGate)
	if run == "" {
		return out, false
	}
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "gate")
	if errors.Is(err, sql.ErrNoRows) {
		return out, false
	}
	if err != nil {
		t.Fatal(err)
	}
	binding, err := f.server.development.operationBinding(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	command, err := gateOperationCommand(source, binding)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := studio.ObserveGateOperation(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	return productGateRun{source, command, observed}, true
}

func productStageRun(t *testing.T, f *sessionFixture, stage flow.DevelopmentStage) string {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
		if binding.Stage == stage && !binding.Retired {
			return state.Nodes[binding.ID].LatestRun
		}
	}
	t.Fatalf("current %s stage is missing", stage)
	return ""
}

func waitProductGateReceipt(t *testing.T, f *sessionFixture) productGateRun {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	lastProgress := ""
	for time.Now().Before(deadline) {
		observeProductGatePrerequisites(t, f, &lastProgress)
		current, found := currentProductGate(t, f)
		if found && current.Observed.Receipt != nil && current.Observed.EffectsSettled && f.server.development.observe().Active == 0 {
			// Flow was observed before Studio's physical receipt read. Refresh it
			// after the session drains so the returned source includes settlement.
			source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), current.Source.Request.Project, current.Source.Request.RunID, current.Source.Operation.ID)
			if err != nil {
				t.Fatal(err)
			}
			current.Source = source
			return current
		}
		time.Sleep(50 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("completed Gate owner receipt boundary was not reached")
	return productGateRun{}
}

// Stop this fixture early only after an actual prerequisite failure has drained.
// A pending claim, occupied resource or running owner is not a test failure.
func observeProductGatePrerequisites(t *testing.T, f *sessionFixture, last *string) {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	progress := map[flow.DevelopmentStage]string{}
	var stopped flow.NodeID
	for _, binding := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
		if binding.Retired || (binding.Stage != flow.DevelopmentImplement && binding.Stage != flow.DevelopmentFinalize && binding.Stage != flow.DevelopmentPrepare) {
			continue
		}
		node, evidence := state.Snapshot.Nodes[binding.ID], state.Nodes[binding.ID]
		progress[binding.Stage] = fmt.Sprintf("%s run=%s state=%s", node.State, evidence.LatestRun, evidence.RunState)
		if node.State == flow.NodeFailed || node.State == flow.NodeParked && evidence.RunState == "suspended" {
			stopped = binding.ID
		}
	}
	current := fmt.Sprint(progress)
	if current != *last {
		t.Logf("Gate prerequisite progress: %s", current)
		*last = current
	}
	if stopped != "" && f.server.development.observe().Active == 0 {
		logProductCompletionDiagnostics(t, f, f.bundle)
		t.Fatalf("Gate prerequisite %s stopped and drained: %+v", stopped, state.Nodes[stopped])
	}
}

func assertProductGateTakeover(t *testing.T, f *sessionFixture, old productGateRun, raw []byte) {
	t.Helper()
	q := old.Source.Request
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, old.Source.Operation.ID)
	if err != nil || after.CurrentEpoch <= q.Epoch || after.CurrentClaimToken == q.ClaimToken || after.RunState != "succeeded" || after.Operation.State != "settled" || !reflect.DeepEqual(after.Request, q) {
		t.Fatal("original Gate operation did not converge through fresh same-Run takeover", after, err)
	}
	if productStageRun(t, f, flow.DevelopmentGate) != q.RunID {
		t.Fatal("Gate was replaced instead of replaying its completed receipt")
	}
	observed, err := studio.ObserveGateOperation(t.Context(), old.Command)
	if err != nil || !reflect.DeepEqual(observed, old.Observed) {
		t.Fatal("Gate/process/candidate evidence changed on replay", observed, err)
	}
	retained, err := os.ReadFile(old.Observed.Reference.Path)
	if err != nil || !bytes.Equal(raw, retained) {
		t.Fatal("original Gate receipt bytes were rewritten", err)
	}
	assertProductGateTakeoverAcceptance(t, f, after, old.Observed.Receipt.Commit)
}

func assertProductGateTakeoverAcceptance(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource, commit string) {
	t.Helper()
	q := source.Request
	var confirmation, claim int64
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Operation.ID')='gate' AND json_extract(evidence,'$.Receipt') IS NOT NULL`, q.RunID).Scan(&confirmation); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.Epoch')=?`, q.RunID, source.CurrentEpoch).Scan(&claim); err != nil || confirmation >= claim {
		t.Fatal("Gate takeover preceded owner receipt confirmation", confirmation, claim, err)
	}
	var artifacts int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, q.RunID).Scan(&artifacts); err != nil || artifacts != 1 {
		t.Fatal("Gate result duplicated or missing", artifacts, err)
	}
	head, err := studio.ObserveIntegrationHead(t.Context(), f.target)
	if err != nil || head != commit {
		t.Fatal("published head differs from the original checked candidate", head, err)
	}
}
