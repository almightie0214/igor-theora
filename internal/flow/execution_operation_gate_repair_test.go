package flow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRecoveredGateRepairPreservesStoppedResultAndReport(t *testing.T) {
	r, q, candidate := confirmationGateFixture(t)
	source := interruptOwnerGateResult(t, r, q)
	binding := ReviewBinding{Candidate: candidate, Gate: ReviewGateReference{Path: "owner/gate.json", Digest: sha256.Sum256([]byte("hard violation"))}, Head: strings.Repeat("1", 40), Commit: strings.Repeat("2", 40), Tree: strings.Repeat("3", 40)}
	report := ReviewGateEvidence{Binding: binding, Outcome: "hard_violation"}
	result := successResult(q)
	result.CommandID, result.ResultID = "owner-gate-repair", "owner-gate-repair"
	result.Class, result.EffectState, result.Outcome, result.Outputs = "parked", "settled", "", nil
	result.Reason, result.RemainingWork = "gate_repair_required", GateRepairRequired
	result.Checkpoint = canonicalJSON(GateRepairCheckpoint{Reason: GateRepairRequired, Gate: report})
	if _, err := r.store.db.Exec(`CREATE TRIGGER gate_repair_fault BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'operation-result-%' BEGIN SELECT RAISE(ABORT,'repair acceptance lost'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, binding.Gate.Digest, result, ""); err == nil {
		t.Fatal("acceptance failure ignored")
	}
	if after := readOperationSource(t, r, q, "gate"); !reflect.DeepEqual(source, after) {
		t.Fatal("failed acceptance changed stopped evidence")
	}
	assertDevelopmentRunSlot(t, r, q.RunID, "quarantined")
	if _, err := r.store.db.Exec(`DROP TRIGGER gate_repair_fault`); err != nil {
		t.Fatal(err)
	}
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, binding.Gate.Digest, result, "")
	if err != nil || len(accepted.Artifacts) != 0 || accepted.Expansion != nil {
		t.Fatal("repair evidence became a passing Gate", accepted, err)
	}
	after := readOperationSource(t, r, q, "gate")
	if !bytes.Equal(source.Result, after.Result) || after.ResultDigest != source.ResultDigest || after.CurrentEpoch != source.CurrentEpoch || after.CurrentClaimToken != source.CurrentClaimToken {
		t.Fatal("original stopped result changed")
	}
	if replay, err := r.AcceptExecutionOperationResult(t.Context(), after, binding.Gate.Digest, result, ""); err != nil || !reflect.DeepEqual(replay, accepted) {
		t.Fatal("repair receipt replay changed", replay, err)
	}
	assertRecoveredGateRepairProjection(t, r, q, report)
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE command_id=?`, "operation-result-"+q.RunID), 1, "duplicate repair acceptance")
}

func assertRecoveredGateRepairProjection(t *testing.T, r Root, q ExecutionRequest, report ReviewGateEvidence) {
	t.Helper()
	detail, err := r.QueryRunDetail(t.Context(), q.Project, q.Goal, q.RunID)
	if err != nil || detail.GateReport == nil || !reflect.DeepEqual(*detail.GateReport, report) || detail.Class != "effect_unknown" {
		t.Fatal("missing separately accepted repair report or rewritten history", detail, err)
	}
	runtime, err := r.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil || runtime.Snapshot.Nodes[q.Node].State != NodeParked || runtime.Observation.QuarantinedSlots != 0 {
		t.Fatal("repair did not remain parked with settled physical effects", runtime, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, q.RunID), 0, "repair generated passing artifacts")
}

func TestRecoveredGateViolationUsesExistingCorrectionWorkflow(t *testing.T) {
	r, q, candidate := recoveredCorrectionGateFixture(t)
	source := interruptOwnerGateResult(t, r, q)
	binding := reviewFixtureBinding()
	binding.Candidate = candidate
	binding.Gate = ReviewGateReference{Path: "owner/gate.json", Digest: sha256.Sum256([]byte("violation"))}
	evidence := ReviewGateEvidence{Binding: binding, Outcome: "hard_violation"}
	result, err := CompleteDevelopmentGateResult(successResult(q), q, evidence)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, evidence.Binding.Gate.Digest, result, "seed")
	if err != nil || accepted.Expansion == nil || accepted.Expansion.Triage == "" || len(accepted.Expansion.AddNodes) != 0 || accepted.Artifacts["gate"].ProducerRun != q.RunID {
		t.Fatal("missing original Gate report and correction plan", accepted, err)
	}
	after := readOperationSource(t, r, q, "gate")
	if !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest || after.CurrentClaimToken != source.CurrentClaimToken {
		t.Fatal("correction rewrote original stopped Gate")
	}
	assignment := claimCorrectionAssignment(t, r, q.Project, "gate-triage", "gate-assignment", "gate-assignment")
	correction, err := r.SettleDevelopmentResult(t.Context(), assignment, accepted.Expansion.Triage)
	if err != nil || correction.Expansion == nil {
		t.Fatal("Gate triage assignment was not accepted", correction, err)
	}
	fixes := 0
	for _, node := range correction.Expansion.AddNodes {
		if node.Stage == DevelopmentFix {
			fixes++
		}
	}
	if fixes != 1 {
		t.Fatal("normal correction planner did not add one Fix", correction.Expansion)
	}
	assertGateCorrectionReplay(t, r, after, evidence.Binding.Gate.Digest, result, accepted, correction.Expansion.NextRevision)
}

func assertGateCorrectionReplay(t *testing.T, r Root, after ExecutionOperationSource, digest [32]byte, result SettleCommand, accepted SettleReceipt, revision uint64) {
	t.Helper()
	q := after.Request
	if replay, err := r.AcceptExecutionOperationResult(t.Context(), after, digest, result, "seed"); err != nil || !reflect.DeepEqual(replay, accepted) {
		t.Fatal("correction replay consumed another round", replay, err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), after, digest, result, "other"); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed assignment replay was accepted", err)
	}
	runtime, err := r.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil || runtime.Snapshot.Bundle.Tasks[0].Graph.Revision.Revision != revision {
		t.Fatal("correction graph revision drifted", err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, q.RunID), 1, "duplicate Gate artifact")
}

func recoveredCorrectionGateFixture(t *testing.T) (Root, ExecutionRequest, ReviewCandidateReference) {
	t.Helper()
	r, q := workspaceImplementFixture(t)
	joinInitialOwnerWorkspace(t, r, q)
	resources := map[NodeID]ExecutionResources{"B-finalize": q.Resources, NodeID(DevelopmentPrepare): q.Resources,
		NodeID(DevelopmentGate): {WritePaths: []string{t.TempDir()}, EffectKeys: []string{"gate-repository"}}}
	for _, stage := range []DevelopmentStage{DevelopmentImplement, DevelopmentFinalize, DevelopmentPrepare} {
		result := normalizedOwnerResult(t, r, q, stage)
		if _, err := r.SettleDevelopmentResult(t.Context(), result, ""); err != nil {
			t.Fatal(stage, err)
		}
		q = claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "after-normal-" + string(stage), Resources: resources})
	}
	return r, q, ReviewCandidateReference{Object: "studio-candidate", Digest: sha256.Sum256([]byte("original candidate"))}
}
