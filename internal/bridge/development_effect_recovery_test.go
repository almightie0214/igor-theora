package bridge

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestUnknownToolReceiptRepairsActiveFlowOperation(t *testing.T) {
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
	if err != nil || source.Operation.State != "unknown" || source.RunState != "running" {
		t.Fatal(source, err)
	}
	pending.Operation.State = "unknown"
	if err = rt.agents.reconcileToolOperation(t.Context(), run.Project, pending, manifest); err != nil {
		t.Fatal("unknown replay changed the owner result", err)
	}
}
