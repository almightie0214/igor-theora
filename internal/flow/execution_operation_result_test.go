package flow

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func normalizedOwnerResult(t *testing.T, r Root, q ExecutionRequest, stage DevelopmentStage) SettleCommand {
	t.Helper()
	base := successResult(q)
	binding := reviewFixtureBinding()
	base.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
	base.CommandID, base.ResultID = "receipt-"+q.RunID, "receipt-"+q.RunID
	var result SettleCommand
	var err error
	switch stage {
	case DevelopmentImplement, DevelopmentFix:
		result, err = CompleteDevelopmentSubmissionResult(base, q, stage, map[string]string{"Object": "studio-submission", "Origin": q.RunID})
	case DevelopmentFinalize:
		material, readErr := r.ReadClaimMaterial(t.Context(), q)
		if readErr != nil {
			t.Fatal(readErr)
		}
		result, err = CompleteDevelopmentFinalizationResult(base, q, material.WorkUnit, DevelopmentFinalizationEvidence{Implementation: DevelopmentImplementationReference{Object: "studio-implementation", Digest: sha256.Sum256([]byte("original implementation"))}})
	case DevelopmentPrepare:
		result, err = CompleteDevelopmentPrepareResult(base, q, DevelopmentPrepareEvidence{Candidate: &ReviewCandidateReference{Object: "studio-candidate", Digest: sha256.Sum256([]byte("original candidate"))}})
	default:
		t.Fatal("unsupported owner fixture", stage)
	}
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func stoppedOwnerResult(t *testing.T, r Root, q ExecutionRequest, operation string, joined bool) ExecutionOperationSource {
	t.Helper()
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, operation, q.Resources.OperationKeys[0]); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, operation, joined); err != nil {
		t.Fatal(err)
	}
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "stopped-"+q.RunID, "stopped-"+q.RunID
	stop.Class, stop.EffectState, stop.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	return readOperationSource(t, r, q, operation)
}

func ownerPrepareFixture(t *testing.T) (Root, ExecutionRequest) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("owner-project", "owner-target", 0)
	b.Tasks[0].Workflow.Development.ConflictAnalysis = &ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "maestro-conductor", BudgetReference: "owner-investigation", MaxAnalyses: 3, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
	integrationReadyBundle(t, r, b)
	prepare := currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, WorkID(DevelopmentPrepare))
	return r, claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "owner-prepare", Resources: map[WorkID]ExecutionResources{
		prepare: {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"owner-repository"}},
	}})
}

func TestExecutionOperationResultSubmissionFinalizationAndPreparationKeepOriginalOwners(t *testing.T) {
	r, q := workspaceImplementFixture(t)
	originalScope := q.Resources
	joinInitialOwnerWorkspace(t, r, q)
	steps := []struct {
		stage DevelopmentStage
		op    string
		port  string
	}{
		{DevelopmentImplement, "seal-submission", "submission"},
		{DevelopmentFinalize, "finalize", "implementation"},
		{DevelopmentPrepare, "prepare", "preparation"},
	}
	for index, step := range steps {
		result := normalizedOwnerResult(t, r, q, step.stage)
		source := stoppedOwnerResult(t, r, q, step.op, index == 1)
		pending, err := r.PendingExecutionOperations(t.Context(), q.Project)
		if err != nil || len(pending) != 1 || pending[0].Operation.ID != step.op {
			t.Fatal("stopped current operation disappeared before result acceptance", pending, err)
		}
		accepted := acceptOriginalOwnerResult(t, r, source, result, step.port)
		pending, err = r.PendingExecutionOperations(t.Context(), q.Project)
		if err != nil || len(pending) != 0 {
			t.Fatal("accepted operation retained pending lifecycle work", pending, err)
		}
		resources := map[WorkID]ExecutionResources{"B-finalize": originalScope, WorkID(DevelopmentPrepare): originalScope, WorkID(DevelopmentGate): originalScope}
		current := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "after-" + step.op, Resources: resources})
		if index == 0 && (current.Handoff == nil || current.Handoff.SourceRun != q.RunID || !reflect.DeepEqual(current.Resources, originalScope)) {
			t.Fatal("late submission did not transfer exact workspace to its finalizer", current)
		}
		if current.Inputs[step.port] != accepted.Artifacts[step.port] {
			t.Fatal("successor did not consume original owner Artifact", current, accepted)
		}
		if index == 2 && current.WorkUnit != WorkID(DevelopmentGate) {
			t.Fatal("late preparation did not advance to normal Gate", current)
		}
		q = current
	}
}

func joinInitialOwnerWorkspace(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", q.Resources.OperationKeys[0]); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "workspace", true); err != nil {
		t.Fatal(err)
	}
}

func acceptOriginalOwnerResult(t *testing.T, r Root, source ExecutionOperationSource, result SettleCommand, port string) SettleReceipt {
	t.Helper()
	q := source.Request
	digest := sha256.Sum256([]byte("Studio receipt " + q.RunID))
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, "")
	if err != nil || accepted.Artifacts[port].ProducerRun != q.RunID {
		t.Fatal(source.Stage, accepted, err)
	}
	after := readOperationSource(t, r, q, source.Operation.ID)
	if after.RunState != "suspended" || after.ResultDigest != source.ResultDigest || !bytes.Equal(after.Result, source.Result) || !reflect.DeepEqual(after.Request, q) {
		t.Fatal("owner acceptance rewrote stopped Run", source.Stage, after)
	}
	if replay, err := r.AcceptExecutionOperationResult(t.Context(), after, digest, result, ""); err != nil || !reflect.DeepEqual(replay, accepted) {
		t.Fatal("owner acceptance replay changed Artifact identity", replay, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, q.Project, q.RunID), 1, "duplicate owner Artifact")
	return accepted
}

func TestExecutionOperationResultReceiptFailureRollsBackArtifactAndProtection(t *testing.T) {
	r, q := ownerPrepareFixture(t)
	result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
	source := stoppedOwnerResult(t, r, q, "prepare", false)
	digest := sha256.Sum256([]byte("owner candidate receipt"))
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_operation_result BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'operation-result-%' BEGIN SELECT RAISE(ABORT,'owner-result receipt failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, ""); err == nil {
		t.Fatal("result receipt failure ignored")
	}
	if after := readOperationSource(t, r, q, "prepare"); !reflect.DeepEqual(after, source) {
		t.Fatal("partial result acceptance changed original operation", after)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, q.Project, q.RunID), 0, "Artifact survived rollback")
	assertDevelopmentRunSlot(t, r, q.RunID, "quarantined")
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_operation_result`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, ""); err != nil {
		t.Fatal(err)
	}
	changed := result
	changed.ResultID = "different-original-receipt"
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, changed, ""); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed accepted result replayed", err)
	}
}

func TestExecutionOperationResultCrashAuditPrecedesSameRunTakeover(t *testing.T) {
	r, q := ownerPrepareFixture(t)
	result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "prepare", q.Resources.OperationKeys[0]); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r = reopenOperationRuntime(t, r)
	approveClaimFixture(t, r, q.Project)
	source := readOperationSource(t, r, q, "prepare")
	digest := sha256.Sum256([]byte("durable candidate before crash"))
	if out, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, ""); err != nil || len(out.Artifacts) != 0 {
		t.Fatal("crash receipt advanced WorkUnit before ordinary claim", out, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?`, q.Project, "operation-result-"+q.RunID), 0, "crash invented accepted success")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, q.Project, q.RunID), 0, "crash receipt created premature Artifact")
	assertOperationConfirmationAudit(t, r, source, digest)
	c := ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "owner-receipt-takeover", Resources: map[WorkID]ExecutionResources{q.WorkUnit: q.Resources}}
	current := claimOperation(t, r, c)
	if current.RunID != q.RunID || current.Epoch == q.Epoch || current.ClaimToken == q.ClaimToken || !current.ResumeExisting {
		t.Fatal(current)
	}
	var confirmationSequence, claimSequence int64
	if err := r.store.db.QueryRow(`SELECT sequence FROM flow_events WHERE project=? AND command_id=?`, q.Project, "operation-effect-"+q.RunID).Scan(&confirmationSequence); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT sequence FROM flow_events WHERE project=? AND command_id=?`, q.Project, c.CommandID).Scan(&claimSequence); err != nil || confirmationSequence >= claimSequence {
		t.Fatal("ordinary claim preceded durable owner confirmation", confirmationSequence, claimSequence, err)
	}
	refresh := readOperationSource(t, r, q, "prepare")
	if _, err := r.AcceptExecutionOperationResult(t.Context(), refresh, digest, result, ""); err != nil {
		t.Fatal("completed crash evidence failed replay after takeover", err)
	}
	if _, err := r.ReadWorkspaceRecoverySource(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("crash synthesized stopped workspace recovery", err)
	}
}

func assertOperationConfirmationAudit(t *testing.T, r Root, source ExecutionOperationSource, digest [32]byte) {
	t.Helper()
	q := source.Request
	var raw []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_events WHERE project=? AND command_id=?`, q.Project, "operation-effect-"+q.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var confirmed ExecutionOperationConfirmation
	if err := json.Unmarshal(raw, &confirmed); err != nil || confirmed.Operation.ID != source.Operation.ID || confirmed.Operation.State != "settled" || confirmed.Receipt != digest {
		t.Fatal("missing typed owner confirmation audit", confirmed, err)
	}
}

func TestExecutionOperationResultRejectsStaleMaterialAndForeignInputs(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*ExecutionOperationSource, *SettleCommand)
	}{
		{"missing-definition", func(s *ExecutionOperationSource, _ *SettleCommand) { s.Material.WorkUnit.Policy = nil }},
		{"replaced-target", func(s *ExecutionOperationSource, _ *SettleCommand) {
			input := s.Request.Inputs["target"]
			input.ID = "another-target"
			s.Request.Inputs["target"] = input
		}},
		{"foreign-result-input", func(_ *ExecutionOperationSource, c *SettleCommand) { c.Outputs[0].Sources = []string{"another-target"} }},
		{"omitted-result-input", func(_ *ExecutionOperationSource, c *SettleCommand) { c.Outputs[0].Sources = nil }},
		{"malformed-identity", func(_ *ExecutionOperationSource, c *SettleCommand) { c.Reason = string([]byte{0xff}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, q := ownerPrepareFixture(t)
			result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
			source := stoppedOwnerResult(t, r, q, "prepare", false)
			test.mutate(&source, &result)
			if _, err := r.AcceptExecutionOperationResult(t.Context(), source, sha256.Sum256([]byte("verified receipt")), result, ""); err == nil {
				t.Fatal("stale source or foreign result input accepted")
			}
			current := readOperationSource(t, r, q, "prepare")
			if current.Operation.State != "unknown" {
				t.Fatal("rejected result settled operation", current)
			}
			assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, q.Project, q.RunID), 0, "rejected input left Artifact")
		})
	}
}
