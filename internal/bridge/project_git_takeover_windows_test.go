//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectFinalizationProductionReceiptTakeover(t *testing.T) {
	f := productPipelineFixture(t)
	installProductGitTakeoverFault(t, f, "finalize")
	registerGateRecoveryTask(t, f)
	source := waitProductGitOwnerReceipt(t, f, flow.DevelopmentFinalize, "finalize")
	claim := assertProductGitReceiptBoundary(t, f, source)
	command, owner := productFinalizationRecoveryReceipt(t, f, source)
	before := conflictTakeoverEvidenceSnapshot(t, f, source.Request.RunID)
	if before.FlowArtifacts != 0 || before.Finalizations != 1 || owner.Reference != before.Reference || owner.Digest != sha256.Sum256(before.Receipt) {
		t.Fatal("finalization did not stop after its original Studio receipt and before Flow acceptance", before, owner)
	}
	commit, err := studio.ObserveImplementationCommit(t.Context(), command.Worktree, command.Submission)
	if err != nil || !commit.EffectsSettled || commit.Commit != before.Implementation.Commit {
		t.Fatal("actual implementation commit was not durably completed", commit, err)
	}
	capture := studio.ImplementationCommand{Worktree: command.Worktree, Commit: commit.Commit, SourceAgentRun: command.Submission.AgentRun, Finalization: command.Finalization}
	captured, err := studio.ObserveImplementationCapture(t.Context(), capture)
	if err != nil || !captured.EffectsSettled || captured.Reference != before.Reference {
		t.Fatal("actual implementation capture was not durably completed", captured, err)
	}
	allocation := filepath.Dir(command.Worktree.Path)
	paths := []string{
		filepath.Join(allocation, "receipt.json"),
		filepath.Join(allocation, fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(command.Submission.WorkExecution)))),
		filepath.Join(allocation, fmt.Sprintf("implementation-capture-%x", sha256.Sum256([]byte(source.Request.RunID)))),
	}
	files := productGitOwnerFiles(t, paths...)
	t.Logf("finalize receipt boundary: run=%s commit=%s native_records=%d artifacts=0", source.Request.RunID, commit.Commit, len(files))

	reopenProductGitTakeover(t, f, source)
	waitProductCompletion(t, f, f.bundle)
	assertProductGitTakeover(t, f, source, claim, owner.Digest)
	after, err := f.server.runtime.agents.store.ObserveImplementationRecovery(t.Context(), command)
	if err != nil || !reflect.DeepEqual(after, owner) {
		t.Fatal("takeover replaced the original finalization receipt", after, err)
	}
	if !reflect.DeepEqual(productGitOwnerFiles(t, paths...), files) {
		t.Fatal("finalization takeover changed original allocation, commit/capture intents or native process receipts")
	}
	assertConflictTakeoverEvidence(t, f, source.Request.RunID, before)
	t.Log("finalize: original owner receipt confirmed before same-Run new claim; commit, capture, source model/Tool/process, Artifact and budget evidence preserved")
}

func TestProjectPreparationProductionReceiptTakeover(t *testing.T) {
	f := productPipelineFixture(t)
	installProductGitTakeoverFault(t, f, "prepare")
	registerGateRecoveryTask(t, f)
	source := waitProductGitOwnerReceipt(t, f, flow.DevelopmentPrepare, "prepare")
	claim := assertProductGitReceiptBoundary(t, f, source)
	command, owner := productPreparationRecoveryReceipt(t, f, source)
	candidate := productPreparationCandidateAtReceipt(t, f, source.Request, command, owner.Reference)
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	if implementation.FlowArtifacts != 1 || candidate.Implementation != implementation.Reference {
		t.Fatal("Prepare lost its accepted source implementation", implementation, candidate)
	}
	allocation := filepath.Join(command.Workspace.Root, candidate.Preparation.WorktreeOwner)
	paths := []string{filepath.Join(allocation, "intent.json"), filepath.Join(allocation, "receipt.json"), filepath.Join(allocation, "candidate")}
	files := productGitOwnerFiles(t, paths...)
	var workspace studio.WorktreeReceipt
	if err := json.Unmarshal(files[filepath.Join(allocation, "receipt.json")], &workspace); err != nil {
		t.Fatal(err)
	}
	workspaceHead := developmentGit(t, workspace.Path, "rev-parse", "HEAD")
	refs := developmentGit(t, command.Workspace.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)", "refs/studio/candidates/")
	if workspaceHead != candidate.Commit || refs == "" {
		t.Fatal("candidate native effects or retention are missing", workspaceHead, refs)
	}
	t.Logf("prepare receipt boundary: run=%s H=%s M=%s native_records=%d artifacts=0", source.Request.RunID, candidate.Head, candidate.Commit, len(files))

	reopenProductGitTakeover(t, f, source)
	waitProductCompletion(t, f, f.bundle)
	assertProductGitTakeover(t, f, source, claim, owner.Digest)
	afterCommand, afterOwner := productPreparationRecoveryReceipt(t, f, source)
	if !reflect.DeepEqual(afterCommand, command) || !reflect.DeepEqual(afterOwner, owner) {
		t.Fatal("Prepare replay replaced its original command, H or candidate receipt", afterCommand, afterOwner)
	}
	afterCandidate, err := studio.ReadCandidate(t.Context(), command.Workspace.GitRepository, owner.Reference)
	if err != nil || !reflect.DeepEqual(afterCandidate, candidate) || !reflect.DeepEqual(productGitOwnerFiles(t, paths...), files) {
		t.Fatal("Prepare replay changed original intent, receipt, candidate or native Git evidence", afterCandidate, err)
	}
	if developmentGit(t, workspace.Path, "rev-parse", "HEAD") != workspaceHead || developmentGit(t, command.Workspace.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)", "refs/studio/candidates/") != refs {
		t.Fatal("Prepare takeover repeated materialization or retention")
	}
	head, err := studio.ObserveIntegrationHead(t.Context(), f.target)
	if err != nil || head != candidate.Commit {
		t.Fatal("publication did not use the original prepared candidate", head, err)
	}
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
	t.Log("prepare: original H/candidate receipt confirmed before same-Run new claim; native Git evidence and source implementation/model/Tool/Artifact/budget unchanged")
}

func productPreparationCandidateAtReceipt(t *testing.T, f *sessionFixture, q flow.ExecutionRequest, command studio.CandidateCommand, ref studio.CandidateReference) studio.CandidateArtifact {
	t.Helper()
	candidate, err := studio.ReadCandidate(t.Context(), command.Workspace.GitRepository, ref)
	if err != nil || candidate.Head != command.Workspace.BaseCommit || candidate.Preparation.RunID != q.RunID {
		t.Fatal("candidate does not retain the original Prepare command and H", candidate, err)
	}
	head, err := studio.ObserveIntegrationHead(t.Context(), f.target)
	if err != nil || head != candidate.Head {
		t.Fatal("preparation crash unexpectedly published the candidate", head, err)
	}
	return candidate
}

func TestProjectFinalizationSuspendedReceiptAcceptance(t *testing.T) {
	f := productPipelineFixture(t)
	installProductGitTakeoverFault(t, f, "finalize")
	// Keep the successful owner operation's settlement fault, but let the
	// ordinary executor durably record its actual effect-unknown result.
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER git_takeover_result_fault`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	source := waitProductGitOwnerReceipt(t, f, flow.DevelopmentFinalize, "finalize")
	source = waitProductSuspendedOperation(t, f, source)
	q := source.Request
	var stopped flow.SettleCommand
	if source.RunState != "suspended" || source.ResultDigest == ([32]byte{}) || json.Unmarshal(source.Result, &stopped) != nil || stopped.Class != "effect_unknown" || stopped.EffectState != "unknown" || stopped.Stop != nil {
		t.Fatal("normal executor did not retain its stopped unknown-effect result", source)
	}
	_, owner := productFinalizationRecoveryReceipt(t, f, source)
	before := conflictTakeoverEvidenceSnapshot(t, f, q.RunID)
	if before.FlowArtifacts != 0 || before.Finalizations != 1 {
		t.Fatal("stopped finalizer crossed the owner result acceptance boundary", before)
	}
	var originalClaim []byte
	if err := f.server.runtime.database.QueryRow(`SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='finalize'`, q.RunID).Scan(&originalClaim); err != nil {
		t.Fatal(err)
	}
	t.Logf("suspended finalization boundary: run=%s original_result_digest=%x artifacts=0", q.RunID, source.ResultDigest)
	reopenFinalizationRecovery(t, f)
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	accepted := waitProductStoppedOwnerResult(t, f, source)
	assertProductStoppedOwnerAcceptance(t, source, owner.Digest, accepted)
	logFinalizationScope(t, f, "after-owner-acceptance")
	waitProductCompletion(t, f, f.bundle)
	assertProductStoppedGitHistory(t, f, source, originalClaim)
	assertConflictTakeoverEvidence(t, f, q.RunID, before)
	t.Log("suspended finalizer receipt accepted once through ordinary wake; original result and claim preserved, no new executor, one producer Artifact and unchanged source usage")
}

func assertProductStoppedOwnerAcceptance(t *testing.T, source flow.ExecutionOperationSource, receipt [32]byte, accepted flow.ExecutionOperationResultReceipt) {
	t.Helper()
	q := source.Request
	if accepted.Source.RunState != "suspended" || !reflect.DeepEqual(accepted.Source.Request, q) || !bytes.Equal(accepted.Source.Result, source.Result) || accepted.Source.ResultDigest != source.ResultDigest || accepted.Receipt != receipt || accepted.Result.Class != "success" || accepted.Settlement.RunID != q.RunID || len(accepted.Settlement.Artifacts) != 1 {
		t.Fatal("owner result was not accepted against the exact original stopped Run", accepted)
	}
}

func assertProductStoppedGitHistory(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource, originalClaim []byte) {
	t.Helper()
	q := source.Request
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "finalize")
	if err != nil || after.RunState != "suspended" || !bytes.Equal(after.OriginClaim, source.OriginClaim) || after.Operation.State != "settled" || !reflect.DeepEqual(after.Request, q) || after.ResultDigest != source.ResultDigest || !bytes.Equal(after.Result, source.Result) {
		t.Fatal("receipt acceptance changed original stopped history or minted another claim", after, err)
	}
	assertProductStoppedGitAccounting(t, f, q, originalClaim)
}

func assertProductStoppedGitAccounting(t *testing.T, f *sessionFixture, q flow.ExecutionRequest, originalClaim []byte) {
	t.Helper()
	var claim []byte
	var runs, artifacts, newClaims, acceptances int
	err := f.server.runtime.database.QueryRow(`SELECT
(SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='finalize'),
(SELECT count(*) FROM flow_execution_records WHERE project=? AND work_unit=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.RunID')=?),
(SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?)`, q.RunID, q.Project, q.WorkUnit, q.RunID, q.RunID, q.RunID, q.Project, "operation-result-"+q.RunID).Scan(&claim, &runs, &artifacts, &newClaims, &acceptances)
	if err != nil || !bytes.Equal(claim, originalClaim) || runs != 1 || artifacts != 1 || newClaims != 1 || acceptances != 1 || productStageRun(t, f, flow.DevelopmentFinalize) != q.RunID {
		t.Fatal("stopped owner result replayed finalization, replaced its producer or duplicated acceptance", runs, artifacts, newClaims, acceptances, err)
	}
}

func waitProductStoppedOwnerResult(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) flow.ExecutionOperationResultReceipt {
	t.Helper()
	q := source.Request
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var raw []byte
		err := f.server.runtime.database.QueryRow(`SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, q.Project, "operation-result-"+q.RunID).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		if err == nil && f.server.development.observe().AdmissionError == "" {
			var receipt flow.ExecutionOperationResultReceipt
			if err := json.Unmarshal(raw, &receipt); err != nil {
				t.Fatal(err)
			}
			return receipt
		}
		time.Sleep(20 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("ordinary wake did not accept the original suspended owner result")
	return flow.ExecutionOperationResultReceipt{}
}

// The fault applies only to an actual production operation's settlement. The
// second fault keeps the original Run running when its error result is delivered;
// no successful owner receipt, claim, result or Artifact is seeded by the test.
func installProductGitTakeoverFault(t *testing.T, f *sessionFixture, operation string) {
	t.Helper()
	for _, fault := range []string{
		fmt.Sprintf(`CREATE TRIGGER git_takeover_settlement_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='%s' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'git takeover fault after owner receipt'); END`, operation),
		fmt.Sprintf(`CREATE TRIGGER git_takeover_result_fault BEFORE INSERT ON flow_work_results
WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.operation_id='%s' AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'git takeover fault before Flow result'); END`, operation),
	} {
		if _, err := f.server.runtime.database.Exec(fault); err != nil {
			t.Fatal(err)
		}
	}
}

func waitProductGitOwnerReceipt(t *testing.T, f *sessionFixture, stage flow.DevelopmentStage, operation string) flow.ExecutionOperationSource {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	lastProgress := ""
	for time.Now().Before(deadline) {
		run := productStageRun(t, f, stage)
		if run != "" {
			source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, operation)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				logProductCompletionDiagnostics(t, f, f.bundle)
				t.Fatal("reading original Git operation", err)
			}
			if err == nil && f.server.development.observe().Active == 0 && productGitOwnerReceiptReady(t, f, source) {
				current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, operation)
				if err != nil {
					t.Fatal(err)
				}
				return current
			}
		}
		lastProgress = productGitTakeoverProgress(t, f, lastProgress)
		time.Sleep(50 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatalf("%s production owner receipt boundary was not reached", operation)
	return flow.ExecutionOperationSource{}
}

func productGitOwnerReceiptReady(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) bool {
	t.Helper()
	if source.Operation.ID == "finalize" {
		var completed int
		if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, source.Request.RunID).Scan(&completed); err != nil {
			t.Fatal(err)
		}
		return completed == 1
	}
	binding, err := f.server.development.operationBinding(t.Context(), source)
	if err != nil {
		t.Fatal("resolving original preparation configuration", err)
	}
	d := binding.Development
	c, found, err := studio.ReadCandidatePreparationCommand(t.Context(), developmentOrigin(source.Request), d.GitRepository, d.WorktreeRoot)
	if err != nil {
		t.Fatal("reading original preparation intent", err)
	}
	if !found {
		return false
	}
	observed, err := studio.ObserveCandidatePreparation(t.Context(), c)
	if err != nil {
		t.Fatal("observing original preparation receipt", err)
	}
	if observed.Failure != nil {
		t.Fatalf("production Prepare retained a failed candidate: %+v", observed.Failure.Evidence)
	}
	return observed.EffectsSettled && observed.Failure == nil && observed.Reference != (studio.CandidateReference{})
}

func productGitTakeoverProgress(t *testing.T, f *sessionFixture, previous string) string {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	progress, err := json.Marshal(struct {
		Tasks map[flow.TaskID]flow.TaskState
		Units map[flow.WorkID]flow.WorkRuntimeEvidence
	}{state.Tasks, state.Units})
	if err != nil {
		t.Fatal(err)
	}
	if string(progress) != previous {
		t.Logf("Git takeover workflow progress: %s", progress)
	}
	observation := f.server.development.observe()
	if observation.Active == 0 {
		assertProductNodeState(t, f, state)
		for _, message := range []string{observation.LastError, observation.AdmissionError} {
			if message != "" && !strings.Contains(message, "git takeover fault") {
				logProductCompletionDiagnostics(t, f, f.bundle)
				t.Fatal("production execution stopped before the injected receipt boundary", observation)
			}
		}
	}
	return string(progress)
}

func productFinalizationRecoveryReceipt(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) (studio.ImplementationRecoveryCommand, studio.ImplementationRecoveryObservation) {
	t.Helper()
	var submission studio.ImplementationSubmission
	if err := developmentInput(source.Material, "submission", &submission); err != nil {
		t.Fatal(err)
	}
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), submission.Project, submission.WorkExecution)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	q := source.Request
	command := studio.ImplementationRecoveryCommand{Worktree: workspace, Submission: submission, Finalization: studio.ImplementationFinalization{WorkUnit: string(q.WorkUnit), RunID: q.RunID}}
	observed, err := f.server.runtime.agents.store.ObserveImplementationRecovery(t.Context(), command)
	if err != nil || !observed.EffectsSettled || observed.Finalization == nil {
		t.Fatal("original implementation owner receipt is not complete", observed, err)
	}
	return command, observed
}

func productPreparationRecoveryReceipt(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) (studio.CandidateCommand, studio.CandidatePreparationObservation) {
	t.Helper()
	binding, err := f.server.development.operationBinding(t.Context(), source)
	if err != nil {
		t.Fatal("resolving original preparation configuration", err)
	}
	d := binding.Development
	command, found, err := studio.ReadCandidatePreparationCommand(t.Context(), developmentOrigin(source.Request), d.GitRepository, d.WorktreeRoot)
	if err != nil || !found {
		t.Fatal("original preparation intent is missing", found, err)
	}
	observed, err := studio.ObserveCandidatePreparation(t.Context(), command)
	if err != nil || !observed.EffectsSettled || observed.Failure != nil || observed.Reference == (studio.CandidateReference{}) {
		t.Fatal("original candidate owner receipt is not complete", observed, err)
	}
	return command, observed
}

func assertProductGitReceiptBoundary(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) []byte {
	t.Helper()
	q := source.Request
	if source.RunState != "running" || len(source.Result) != 0 || source.ResultDigest != ([32]byte{}) || source.Operation.State == "settled" || source.Request.RunID != q.RunID {
		t.Fatal("Git receipt crash no longer has its original running claim and unaccepted result", source)
	}
	var artifacts, confirmations int
	var claim []byte
	err := f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_execution_operation_confirmations WHERE run_id=? AND operation_id=?),
(SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id=?)`, q.RunID, q.RunID, source.Operation.ID, q.RunID, source.Operation.ID).Scan(&artifacts, &confirmations, &claim)
	if err != nil || artifacts != 0 || confirmations != 0 || len(claim) == 0 {
		t.Fatal("Flow crossed the owner-receipt fault before restart", artifacts, confirmations, err)
	}
	return claim
}

func reopenProductGitTakeover(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) {
	t.Helper()
	oldDatabase := f.server.runtime.database
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := oldDatabase.Ping(); err == nil {
		t.Fatal("API close did not close the original owner database")
	}
	// Startup also uses ordinary admission. Retain both faults until the new
	// Studio store is connected to its production provider wire fixture.
	reopenProductGateFixture(t, f)
	q := source.Request
	retained, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, source.Operation.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertProductGitReceiptBoundary(t, f, retained)
	for _, fault := range []string{"git_takeover_settlement_fault", "git_takeover_result_fault"} {
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER ` + fault); err != nil {
			t.Fatal(err)
		}
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, source.Operation.ID)
		if err != nil {
			t.Fatal(err)
		}
		// Flow persists the claim before the session publishes its dispatch.
		// Wait for that observation before consulting completion diagnostics.
		if current.RunState != "running" && hasReplacementExecution(t, f.server.runtime.database, q) &&
			f.server.development.observe().AdmissionError == "" {
			t.Logf("%s original execution retired; a new execution was admitted", source.Operation.ID)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatalf("ordinary wake did not reclaim the original %s Run", source.Operation.ID)
}

func assertProductGitTakeover(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource, claim []byte, receipt [32]byte) {
	t.Helper()
	q := source.Request
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, source.Operation.ID)
	if err != nil || after.RunState == "running" || !bytes.Equal(after.OriginClaim, source.OriginClaim) || after.Operation.State != "settled" || !reflect.DeepEqual(after.Request, q) || !reflect.DeepEqual(after.Material.Inputs, source.Material.Inputs) {
		t.Fatal("Git owner receipt did not converge through the same Run with original request/input", after, err)
	}
	if productStageRun(t, f, source.Stage) == q.RunID {
		t.Fatal("recovery reused the retired stage execution")
	}
	assertProductGitOwnerConfirmation(t, f, source, claim, receipt)
	receiptEvent, claimEvent := assertProductGitClaimOrder(t, f, q.RunID)
	var runs, artifacts int
	err = f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_execution_records WHERE project=? AND work_unit=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?)`, q.Project, q.WorkUnit, q.RunID).Scan(&runs, &artifacts)
	if err != nil || runs < 2 || artifacts != 0 {
		t.Fatal("recovery failed to create a new execution or late receipt changed the old producer", runs, artifacts, err)
	}
	t.Logf("%s confirmation sequence=%d precedes claim sequence=%d; original claim bytes retained; one Run/Artifact", source.Operation.ID, receiptEvent, claimEvent)
}

func assertProductGitOwnerConfirmation(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource, claim []byte, receipt [32]byte) {
	t.Helper()
	q := source.Request
	var retained, digest, confirmation []byte
	err := f.server.runtime.database.QueryRow(`SELECT o.claim,c.receipt_digest,c.current_claim FROM flow_execution_operations o
JOIN flow_execution_operation_confirmations c USING(project,run_id,operation_id) WHERE o.project=? AND o.run_id=? AND o.operation_id=?`, q.Project, q.RunID, source.Operation.ID).Scan(&retained, &digest, &confirmation)
	var confirmed flow.ConfirmExecutionOperationCommand
	if err != nil || !bytes.Equal(retained, claim) || !bytes.Equal(digest, receipt[:]) || json.Unmarshal(confirmation, &confirmed) != nil || confirmed.Source == nil || !reflect.DeepEqual(confirmed.Source.Request, q) || confirmed.NotStarted {
		t.Fatal("original claim or exact owner receipt changed during confirmation", confirmed, err)
	}
}

func assertProductGitClaimOrder(t *testing.T, f *sessionFixture, run string) (int64, int64) {
	t.Helper()
	var receiptEvent, claimEvent int64
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND command_id=?`, run, "operation-effect-"+run).Scan(&receiptEvent); err != nil {
		t.Fatal("missing pre-admission owner effect confirmation", err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.RunID')=?`, run, run).Scan(&claimEvent); err != nil || receiptEvent <= claimEvent {
		t.Fatal("owner receipt preceded its original execution admission", receiptEvent, claimEvent, err)
	}
	return receiptEvent, claimEvent
}

// Snapshot only the original completed owner's bounded local record directories.
// Comparing the entire file set detects another native Git launch or a rewritten
// intent/result even when the final commit or retention ref happens to match.
func productGitOwnerFiles(t *testing.T, paths ...string) map[string][]byte {
	t.Helper()
	out := make(map[string][]byte)
	for _, root := range paths {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("unexpected non-regular owner record %s", path)
			}
			out[path], err = os.ReadFile(path)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func waitProductSuspendedOperation(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) flow.ExecutionOperationSource {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), source.Request.Project, source.Request.RunID, source.Operation.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.RunState == "suspended" && current.ResultDigest != ([32]byte{}) {
			return current
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("original owner operation was not observed and accepted as suspended")
	return flow.ExecutionOperationSource{}
}

func logFinalizationScope(t *testing.T, f *sessionFixture, boundary string) flow.ExecutionScopeReceipt {
	t.Helper()
	scope, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("finalization scope %s: command=%s revision=%d active=%v end_reason=%s", boundary, scope.CommandID, scope.Revision, scope.Active, scope.EndReason)
	return scope
}

func reopenFinalizationRecovery(t *testing.T, f *sessionFixture) {
	t.Helper()
	scopeBefore := logFinalizationScope(t, f, "before-pause")
	setProductRecoveryPause(t, f, true, "pause-finalization-recovery")
	logFinalizationScope(t, f, "before-close")
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	database, err := openDatabase(t.Context(), filepath.Join(f.config.DataDir, "bridge.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.Exec(`DROP TRIGGER git_takeover_settlement_fault`); err != nil {
		t.Fatal(err)
	}
	if err = database.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	scopeAfter := logFinalizationScope(t, f, "after-reopen")
	if !scopeAfter.Active || scopeAfter.CommandID != scopeBefore.CommandID || scopeAfter.Revision != scopeBefore.Revision {
		t.Fatal("paused startup ended or replaced the accepted Start", scopeBefore, scopeAfter)
	}
	setProductRecoveryPause(t, f, false, "continue-finalization-recovery")
}
