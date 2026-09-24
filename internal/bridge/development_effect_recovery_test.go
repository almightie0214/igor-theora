package bridge

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestUnknownToolIntentDoesNotReclassifyLiveOperation(t *testing.T) {
	_, _, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	claim, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "active-process", ReplayClass: flow.ReplaySideEffectFree, Resources: map[flow.NodeID]flow.ExecutionResources{"produce": {OperationKeys: []string{"resource"}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	run := *claim.Request
	manifest := admitDetailFixture(t, rt, run)
	call := "call"
	operation := "process-" + string(manifest.ID) + "-" + call
	if acquired, err := rt.root.flow.ReserveExecutionOperation(t.Context(), run, operation, "resource"); err != nil || !acquired {
		t.Fatal(acquired, err)
	}
	receipt, _ := json.Marshal(map[string]any{"Dispatch": "process-dispatch", "Invocation": "invocation", "Call": call, "Run": manifest.ID, "Status": studio.ToolEffectUnknown})
	if _, err := rt.database.Exec("INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)", manifest.ID, call, receipt); err != nil {
		t.Fatal(err)
	}
	pending := flow.PendingExecutionOperation{RunID: run.RunID, Operation: flow.ExecutionOperation{ID: operation, Key: "resource", State: "active"}}
	if err := rt.agents.reconcileToolOperation(t.Context(), run.Project, pending, manifest); err != nil {
		t.Fatal(err)
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), run.Project, run.RunID, operation)
	if err != nil || source.Operation.State != "active" || source.RunState != "running" {
		t.Fatal(source, err)
	}
	if err = rt.agents.reconcileToolOperation(t.Context(), run.Project, pending, manifest); err != nil {
		t.Fatal("unknown replay changed the owner result", err)
	}
	assertToolWriterRelease(t, rt, run, manifest, pending)
}

func assertToolWriterRelease(t *testing.T, rt *bridgeRuntime, run flow.ExecutionRequest, m studio.RunManifest, pending flow.PendingExecutionOperation) {
	t.Helper()
	// This owner-composition fixture supplies exact native cleanup evidence;
	// Studio's TestProcessNativeTimeout obtains those fields from a real child.
	if _, err := rt.database.Exec(`UPDATE studio_process_calls SET receipt=json_set(receipt,'$.Activated',json('true'),'$.Exited',json('true'),'$.DescendantsCleared',json('true'),'$.StopReason','canceled') WHERE run_id=? AND call_id='call'`, m.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := rt.agents.reconcileToolOperation(t.Context(), run.Project, pending, m); err != nil {
			t.Fatal("cleanup receipt replay", err)
		}
	}
	if err := rt.root.flow.ValidateExecutionOperationAvailable(t.Context(), run, "resource"); err != nil {
		t.Fatal("cleanup kept local writer locked", err)
	}
	if err := rt.root.flow.ValidateExecutionProcessAvailable(t.Context(), run, "resource"); !errors.Is(err, flow.ErrOperationProtected) {
		t.Fatal("local cleanup authorized another remote-capable process", err)
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), run.Project, run.RunID, pending.Operation.ID)
	if err != nil || source.Operation.State != "unknown" {
		t.Fatal("cleanup falsified effect settlement", source.Operation, err)
	}
	delay, err := (&developmentSession{rt: rt, config: DevelopmentSessionConfig{API: LocalAPIConfig{Project: run.Project}}}).recoveryRetryAfter(t.Context(), 0)
	if err != nil || delay <= 0 {
		t.Fatal("pending unknown lost reobservation", delay, err)
	}
}
