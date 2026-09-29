package flow

import (
	"bytes"
	"crypto/sha256"
	"reflect"
	"testing"
)

func TestExecutionOperationGateResultPreservesOriginalResultAndRollsBack(t *testing.T) {
	r, q, candidate := confirmationGateFixture(t)
	source := interruptOwnerGateResult(t, r, q)
	binding := reviewFixtureBinding()
	binding.Candidate = candidate
	binding.Gate = ReviewGateReference{Path: "original/gate.json", Digest: sha256.Sum256([]byte("native Gate result"))}
	evidence := ReviewGateEvidence{Binding: binding, Outcome: "hard_violation"}
	base := successResult(q)
	base.CommandID, base.ResultID = "completed-owner-gate", "completed-owner-gate"
	failed, err := CompleteDevelopmentGateResult(base, q, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`CREATE TRIGGER gate_acceptance_fault BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'operation-result-%' BEGIN SELECT RAISE(ABORT,'Gate result acceptance lost'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, evidence.Binding.Gate.Digest, failed, ""); err == nil {
		t.Fatal("Gate acceptance ignored durable receipt failure")
	}
	if after := readOperationSource(t, r, q, "gate"); !reflect.DeepEqual(after, source) {
		t.Fatal("failed Gate acceptance changed original result or operation", after)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, q.RunID), 0, "Gate Artifact survived rollback")
	assertDevelopmentRunSlot(t, r, q.RunID, "quarantined")
	if _, err := r.store.db.Exec(`DROP TRIGGER gate_acceptance_fault`); err != nil {
		t.Fatal(err)
	}
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, evidence.Binding.Gate.Digest, failed, "")
	if err != nil || accepted.Expansion == nil || accepted.Expansion.Triage == "" || len(accepted.Expansion.AddNodes) != 0 {
		t.Fatal("failed Gate did not install a fresh triage", accepted, err)
	}
	if after := readOperationSource(t, r, q, "gate"); !sameAcceptedGateSource(after, source) {
		t.Fatal("accepted Gate result changed original result or operation", after)
	}
	assertAcceptedGateTriage(t, r, q, accepted)
}

func assertAcceptedGateTriage(t *testing.T, r Root, q ExecutionRequest, accepted SettleReceipt) {
	t.Helper()
	bundle := mustQueryBundle(t, r, q.Project, q.Goal)
	graph := lineageTask(bundle, q.Task).Graph
	if _, managed := developmentBinding(graph, accepted.Expansion.Triage); managed {
		t.Fatal("triage became a development stage binding")
	}
	triage := triageMaterial(graph, accepted.Expansion.Triage)
	if triage == nil || triage.Gate != q.Node {
		t.Fatal("fresh triage is not bound to the accepted Gate", triage)
	}
	var state string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, graph.Revision.ID, graph.Revision.Revision, accepted.Expansion.Triage).Scan(&state); err != nil || state != "pending" {
		t.Fatal("fresh Gate triage is not pending", state, err)
	}
}

func sameAcceptedGateSource(after, source ExecutionOperationSource) bool {
	return after.Operation.ID == source.Operation.ID && after.Operation.Key == source.Operation.Key && after.Operation.State == "settled" &&
		after.ResultDigest == source.ResultDigest && bytes.Equal(after.Result, source.Result) &&
		after.Request.RunID == source.Request.RunID && after.Request.Epoch == source.Request.Epoch &&
		after.Request.ClaimToken == source.Request.ClaimToken
}

func interruptOwnerGateResult(t *testing.T, r Root, q ExecutionRequest) ExecutionOperationSource {
	t.Helper()
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "gate", "gate-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "gate", false); err != nil {
		t.Fatal(err)
	}
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "interrupted-owner-gate", "interrupted-owner-gate"
	stop.Class, stop.EffectState, stop.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	return readOperationSource(t, r, q, "gate")
}
