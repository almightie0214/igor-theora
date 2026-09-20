package flow

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func TestExecutionOperationGateResultPreservesOriginalResultAndRollsBack(t *testing.T) {
	r, q, candidate := confirmationGateFixture(t)
	source := interruptOwnerGateResult(t, r, q)
	evidence := ReviewGateEvidence{Binding: ReviewBinding{Candidate: candidate, Gate: ReviewGateReference{Path: "original/gate.json", Digest: sha256.Sum256([]byte("native Gate result"))}}, Outcome: "pass"}
	base := successResult(q)
	base.CommandID, base.ResultID = "completed-owner-gate", "completed-owner-gate"
	result, err := CompleteDevelopmentGateResult(base, q, evidence)
	if err != nil {
		t.Fatal(err)
	}
	violation := evidence
	violation.Outcome = "hard_violation"
	failed, err := CompleteDevelopmentGateResult(base, q, violation)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, evidence.Binding.Gate.Digest, failed, ""); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatal("a failed Gate without a correction assignment was treated as passing", err)
	}
	if _, err := r.store.db.Exec(`CREATE TRIGGER gate_acceptance_fault BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'operation-result-%' BEGIN SELECT RAISE(ABORT,'Gate result acceptance lost'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, evidence.Binding.Gate.Digest, result, ""); err == nil {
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
	acceptOriginalOwnerResult(t, r, source, result, "gate")
	current := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "review-after-owner-gate"})
	if current.Node != NodeID(DevelopmentReview) || current.RunID == q.RunID || current.Inputs["gate"].ProducerRun != q.RunID {
		t.Fatal("original completed Gate did not feed normal Review admission", current)
	}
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
