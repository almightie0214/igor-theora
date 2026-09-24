//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionApprovedGateCancelReentersAndCompletes(t *testing.T) {
	f := productPipelineFixture(t)
	registerGateRecoveryTask(t, f)
	started := waitProductGateBuild(t, f)
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	setProductRecoveryPause(t, f, true, "pause-inflight-gate")
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	observed, err := studio.ObserveGateOperation(t.Context(), started.Command)
	if err != nil || observed.Receipt == nil || !observed.EffectsSettled || !observed.Cancelled || !observed.Receipt.Build.Activated || observed.Receipt.Check.Activated || observed.Receipt.Outcome != studio.StructuralGateOperationalFailure {
		t.Fatal("actual running Gate was not cancelled and joined", observed, err)
	}
	reopenProductGateFixture(t, f)
	old, found := currentProductGate(t, f)
	if !found || old.Source.RunState != "suspended" || !reflect.DeepEqual(old.Observed, observed) {
		t.Fatal("reopen lost original cancellation evidence", old)
	}
	setProductRecoveryPause(t, f, false, "unpause-cancelled-gate")
	// A plain wake has no resume intent. The source remains the exact stopped
	// attempt, even after the normal owner reconciliation pass has consumed it.
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	assertProductGateNeedsResume(t, f, old)
	resumeProductGateTask(t, f, old, "resume-cancelled-gate")
	waitProductCompletion(t, f, f.bundle, 2)
	assertProductGateFreshAttempt(t, f, old)
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
	t.Log("joined cancellation required explicit task resume; fresh Gate/Review/Publish completed with original implementation, semantic round and budget")
}

func resumeProductGateTask(t *testing.T, f *sessionFixture, old productGateRun, id string) {
	t.Helper()
	var control flow.ExecutionControlQuery
	f.api(t, "/api/flow/control/query", localQuery{Project: "project"}, &control)
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: f.bundle.ID}, &state)
	command := sessionWakeCommand{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID, CommandID: id, ResumeStopped: true,
		ExpectedRevision: state.Snapshot.Bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: control.ScopeRevision, ExpectedControlRevision: control.Control.Revision}
	var wake flow.ExecutionWakeReceipt
	f.api(t, "/api/development/wake", command, &wake)
	if len(wake.Sources) != 1 || wake.Sources[0].Run != old.Source.Request.RunID || wake.Sources[0].ResultDigest != old.Source.ResultDigest {
		t.Fatal("resume intent did not bind exactly the original stopped source", wake)
	}
	var replay flow.ExecutionWakeReceipt
	f.api(t, "/api/development/wake", command, &replay)
	if !reflect.DeepEqual(wake, replay) {
		t.Fatal("lost-response replay changed explicit resume intent", wake, replay)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: f.bundle.ID}, &state)
		for _, binding := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
			if binding.ID == old.Source.Request.Node && binding.Retired {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("explicit task resume did not install a fresh owner Gate attempt")
}

func waitProductGateBuild(t *testing.T, f *sessionFixture) productGateRun {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	lastProgress := ""
	for time.Now().Before(deadline) {
		observeProductGatePrerequisites(t, f, &lastProgress)
		current, found := currentProductGate(t, f)
		if found && current.Observed.Intent != nil {
			if current.Observed.Receipt != nil {
				t.Fatal("Gate completed before the actual build interruption", current.Observed)
			}
			// Only the actual Go child creates this cache file after activation.
			marker := filepath.Join(current.Command.Scratch, "structural-gate", "cache", "README")
			if _, err := os.Stat(marker); err == nil {
				return current
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("actual Gate build never activated")
	return productGateRun{}
}

func setProductRecoveryPause(t *testing.T, f *sessionFixture, paused bool, command string) {
	t.Helper()
	var current flow.ExecutionControlQuery
	f.api(t, "/api/flow/control/query", localQuery{Project: "project"}, &current)
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: command, Paused: paused,
		ExpectedRevision: current.Control.Revision, ExpectedScopeRevision: current.ScopeRevision, Reason: command}, nil)
}

func assertProductGateNeedsResume(t *testing.T, f *sessionFixture, old productGateRun) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sources, err := f.server.runtime.root.flow.QueryOwnerGateSources(t.Context(), "project")
		if err != nil || len(sources) != 1 || sources[0].Request.RunID != old.Source.Request.RunID || sources[0].ResumeCommand != "" {
			t.Fatal("plain wake changed the stopped source or manufactured resume intent", sources, err)
		}
		var confirmations int
		if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_execution_operation_confirmations WHERE run_id=? AND operation_id='gate'`, old.Source.Request.RunID).Scan(&confirmations); err != nil {
			t.Fatal(err)
		}
		if confirmations == 1 && f.server.development.observe().Active == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("normal wake did not reconcile the stopped Gate receipt")
}

func assertProductGateFreshAttempt(t *testing.T, f *sessionFixture, old productGateRun) {
	t.Helper()
	next, found := currentProductGate(t, f)
	if !found || next.Source.Request.RunID == old.Source.Request.RunID || next.Observed.Receipt == nil || next.Observed.Receipt.Outcome != studio.StructuralGatePass {
		t.Fatal("fresh Gate attempt did not complete", next)
	}
	before, after := old.Observed.Receipt, next.Observed.Receipt
	if before.Command.Execution.Scratch == after.Command.Execution.Scratch || before.Command.Execution.ScopeDigest == after.Command.Execution.ScopeDigest || before.Approval.ID == after.Approval.ID {
		t.Fatal("fresh attempt reused old process capability or scratch", before.Command, after.Command)
	}
	assertProductGateStoppedEvidence(t, f, old)
	assertProductGateRetryPolicy(t, f, old, next)
	head, err := studio.ObserveIntegrationHead(t.Context(), f.target)
	if err != nil || head != after.Commit {
		t.Fatal("published head differs from freshly checked candidate", head, err)
	}
}

func assertProductGateStoppedEvidence(t *testing.T, f *sessionFixture, old productGateRun) {
	t.Helper()
	original, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", old.Source.Request.RunID, "gate")
	if err != nil || original.RunState != "suspended" || !bytes.Equal(original.Result, old.Source.Result) || original.ResultDigest != old.Source.ResultDigest {
		t.Fatal("original stopped Run result was changed", original, err)
	}
	retained, err := studio.ObserveGateOperation(t.Context(), old.Command)
	if err != nil || !reflect.DeepEqual(retained, old.Observed) {
		t.Fatal("original Gate/process receipt was changed", retained, err)
	}
}

func assertProductGateRetryPolicy(t *testing.T, f *sessionFixture, old, next productGateRun) {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	graph := state.Snapshot.Bundle.Tasks[0].Graph
	var prior, current flow.DevelopmentNodeBinding
	for _, node := range graph.Development.Nodes {
		if node.ID == old.Source.Request.Node {
			prior = node
		}
		if node.ID == next.Source.Request.Node {
			current = node
		}
	}
	if !prior.Retired || current.Retired || prior.Round == 0 || current.Round != prior.Round || current.BranchID != prior.BranchID || !reflect.DeepEqual(graph.Development.Executors, f.bundle.Tasks[0].Graph.Development.Executors) || !reflect.DeepEqual(next.Source.Material.Node.Policy, old.Source.Material.Node.Policy) {
		t.Fatal("owner retry changed semantic round or policy", prior, current, graph.Development.Executors)
	}
}
