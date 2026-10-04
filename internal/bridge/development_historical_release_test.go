package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestHistoricalToolCleanupReconcilesWithoutRewritingRelease(t *testing.T) {
	rt, original, current := developmentEffectPair(t)
	manifest := admitDetailFixture(t, rt, original)
	operation := "process-" + string(manifest.ID) + "-call"
	if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), original, operation, "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := rt.root.flow.SettleExecutionOperation(t.Context(), original, operation, false); err != nil {
		t.Fatal(err)
	}
	process := map[string]any{"Run": manifest.ID, "Call": "call", "Dispatch": "original-process", "Invocation": "original-invocation", "Status": studio.ToolEffectUnknown, "Activated": true, "Exited": true, "DescendantsCleared": true, "DrainComplete": true, "StopReason": "canceled"}
	raw, _ := json.Marshal(process)
	if _, err := rt.database.Exec(`INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)`, manifest.ID, "call", raw); err != nil {
		t.Fatal(err)
	}
	claim, release, digest := installHistoricalToolRelease(t, rt, original, operation, sha256.Sum256(raw))
	pending := flow.PendingExecutionOperation{RunID: original.RunID, Operation: flow.ExecutionOperation{ID: operation, Key: "repo", State: "unknown"}}
	if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), current, "process-current", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for range 2 {
		if err := rt.agents.reconcileToolOperation(t.Context(), original.Project, pending, manifest); err != nil {
			t.Fatal("historical exact cleanup receipt", err)
		}
		assertHistoricalReleaseUnchanged(t, rt, original, operation, claim, release, digest)
		assertCurrentToolWriterHeld(t, rt, original, current)
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), original.Project, original.RunID, operation)
	if err != nil || source.Operation.State != "unknown" {
		t.Fatal("cleanup changed semantic uncertainty", source.Operation, err)
	}
	// A later conclusive owner receipt must still take the confirmation path.
	process["Status"] = studio.ToolSucceeded
	raw, _ = json.Marshal(process)
	if _, err := rt.database.Exec(`UPDATE studio_process_calls SET receipt=? WHERE run_id=? AND call_id='call'`, raw, manifest.ID); err != nil {
		t.Fatal(err)
	}
	if err := rt.agents.reconcileToolOperation(t.Context(), original.Project, pending, manifest); err != nil {
		t.Fatal("late conclusive receipt", err)
	}
	source, err = rt.root.flow.ReadExecutionOperationSource(t.Context(), original.Project, original.RunID, operation)
	if err != nil || source.Operation.State != "settled" {
		t.Fatal("conclusive receipt not accepted", source.Operation, err)
	}
	assertHistoricalReleaseUnchanged(t, rt, original, operation, claim, release, digest)
	assertCurrentToolWriterHeld(t, rt, original, current)
}

func installHistoricalToolRelease(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, operation string, receipt [32]byte) ([]byte, []byte, [32]byte) {
	t.Helper()
	claim, _ := json.Marshal(q)
	claim = append(claim[:len(claim)-1], []byte(`,"Epoch":17,"ClaimToken":"historical-owner"}`)...)
	event, _ := json.Marshal(struct{ Request json.RawMessage }{claim})
	if _, err := rt.database.Exec(`INSERT INTO flow_events(project,entity_id,command_id,run_id,evidence) VALUES(?,?,?,?,?)`, q.Project, q.RunID, "historical-claim", q.RunID, event); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.database.Exec(`UPDATE flow_execution_operations SET claim=? WHERE project=? AND run_id=? AND operation_id=?`, claim, q.Project, q.RunID, operation); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.database.Exec(`INSERT INTO flow_execution_operation_releases VALUES(?,?,?,?,?,?)`, q.Project, q.RunID, operation, "repo", claim, receipt[:]); err != nil {
		t.Fatal(err)
	}
	command := operation + "-local-release"
	release, _ := json.Marshal(struct {
		Request                     json.RawMessage
		CommandID, OperationID, Key string
		Receipt                     [32]byte
	}{claim, command, operation, "repo", receipt})
	envelope, _ := json.Marshal(struct {
		Kind    string
		Payload json.RawMessage
	}{"release_execution_operation_resources", release})
	digest := sha256.Sum256(envelope)
	if _, err := rt.database.Exec(`INSERT INTO flow_receipts(project,command_id,payload_digest,result_identity) VALUES(?,?,?,?)`, q.Project, command, digest[:], release); err != nil {
		t.Fatal(err)
	}
	return claim, release, digest
}

func assertHistoricalReleaseUnchanged(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, operation string, claim, release []byte, digest [32]byte) {
	t.Helper()
	var storedClaim, storedRelease, storedDigest []byte
	if err := rt.database.QueryRow(`SELECT l.claim,r.result_identity,r.payload_digest FROM flow_execution_operation_releases l JOIN flow_receipts r ON r.project=l.project AND r.command_id=? WHERE l.project=? AND l.run_id=? AND l.operation_id=?`, operation+"-local-release", q.Project, q.RunID, operation).Scan(&storedClaim, &storedRelease, &storedDigest); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storedClaim, claim) || !bytes.Equal(storedRelease, release) || !bytes.Equal(storedDigest, digest[:]) {
		t.Fatal("historical raw release or digest was rewritten")
	}
}

func assertCurrentToolWriterHeld(t *testing.T, rt *bridgeRuntime, original, current flow.ExecutionRequest) {
	t.Helper()
	if err := rt.root.flow.ValidateExecutionOperation(t.Context(), current, "process-current", "repo"); err != nil {
		t.Fatal("current operation changed", err)
	}
	if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), original, "process-contender", "repo"); ok || err != nil && !errors.Is(err, flow.ErrOperationContended) {
		t.Fatal("historical receipt released current physical writer", ok, err)
	}
}
