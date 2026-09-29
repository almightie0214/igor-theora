//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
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

func TestProjectSubmissionProductionReceiptTakeover(t *testing.T) {
	f := productPipelineFixture(t)
	installProductSubmissionFault(t, f, true)
	registerGateRecoveryTask(t, f)
	before := waitProductSubmissionReceipt(t, f)
	if before.Source.RunState != "running" || len(before.Source.Result) != 0 {
		t.Fatal("submission crash did not retain the original running Flow execution", before.Source)
	}
	workspace := snapshotProductSubmissionWorkspace(t, f, before.Evidence.Manifest)
	reopenProductSubmission(t, f, before, true)
	after := awaitProductSubmissionHandoff(t, f, before)
	if after.RunState != "succeeded" || after.CurrentEpoch <= before.Source.Request.Epoch || after.CurrentClaimToken == before.Source.Request.ClaimToken {
		t.Fatal("submission receipt did not complete through fresh same-Run admission", after)
	}
	assertProductSubmissionAdmissionOrder(t, f, after)
	assertProductSubmissionEvidence(t, f, before)
	assertProductSubmissionWorkspace(t, f, before.Evidence.Manifest, workspace, true)
	finishProductSubmission(t, f, before, workspace)
	t.Log("ordinary reopen/wake confirmed the original sealed submission before same-Run takeover; model, Tool, result, budget, checkout and index were preserved before the original finalization handoff")
}

func TestProjectSubmissionStoppedOwnerReceiptConverges(t *testing.T) {
	f := productPipelineFixture(t)
	// The owner effect confirmation fails after the real seal; ordinary Flow
	// settlement is allowed to retain its actual effect_unknown result.
	installProductSubmissionFault(t, f, false)
	registerGateRecoveryTask(t, f)
	before := waitProductSubmissionReceipt(t, f)
	var original flow.SettleCommand
	if json.Unmarshal(before.Source.Result, &original) != nil || original.Class != "effect_unknown" || original.EffectState != "unknown" || original.Stop != nil || before.Source.ResultDigest == ([32]byte{}) {
		t.Fatal("original Flow result did not retain the actual unknown owner effect", original)
	}
	assertProductSubmissionStoppedOrigin(t, f, before)
	workspace := snapshotProductSubmissionWorkspace(t, f, before.Evidence.Manifest)
	reopenProductSubmission(t, f, before, false)
	awaitProductSubmissionHandoff(t, f, before)
	accepted := readProductStoppedSubmissionAcceptance(t, f, before)
	assertProductSubmissionStoppedOrigin(t, f, before)
	assertProductSubmissionEvidence(t, f, before)
	assertProductSubmissionWorkspace(t, f, before.Evidence.Manifest, workspace, true)
	finishProductSubmission(t, f, before, workspace)
	assertProductSubmissionStoppedOrigin(t, f, before)
	if after := readProductStoppedSubmissionAcceptance(t, f, before); !bytes.Equal(after, accepted) {
		t.Fatal("downstream execution or duplicate wake rewrote the original owner acceptance")
	}
	assertProductStoppedSubmissionOrder(t, f, before.Source.Request)
	t.Log("ordinary reopen/wake consumed the sealed owner result without another Implement claim or model; original suspended effect_unknown bytes and digest survived finalization, Gate, independent Review and publication")
}

type productSubmissionEvidence struct {
	Submission                          studio.ImplementationSubmission
	Result                              studio.LoopResult
	Digest                              [32]byte
	Manifest                            studio.RunManifest
	Receipt, LoopResult, Budget, Origin []byte
	Models, Tools, Processes, Seals     int
}

type productSubmissionCrash struct {
	Source    flow.ExecutionOperationSource
	Evidence  productSubmissionEvidence
	Resources []byte
}

type productSubmissionWorkspace struct {
	Receipt studio.WorktreeReceipt
	Files   map[string][]byte
	Index   []byte
	Root    os.FileInfo
}

func installProductSubmissionFault(t *testing.T, f *sessionFixture, abortResult bool) {
	t.Helper()
	faults := []string{`CREATE TRIGGER submission_effect_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='seal-submission' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'submission takeover fault after actual owner seal'); END`}
	if abortResult {
		faults = append(faults, `CREATE TRIGGER submission_result_fault BEFORE INSERT ON flow_work_results
WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.operation_id='seal-submission' AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'submission takeover fault before Flow result'); END`)
	}
	for _, fault := range faults {
		if _, err := f.server.runtime.database.Exec(fault); err != nil {
			t.Fatal(err)
		}
	}
}

func waitProductSubmissionReceipt(t *testing.T, f *sessionFixture) productSubmissionCrash {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		run := productStageRun(t, f, flow.DevelopmentImplement)
		if run != "" {
			_, _, _, found, err := f.server.runtime.agents.store.ReadImplementationSubmissionResult(t.Context(), run)
			if err != nil {
				t.Fatal(err)
			}
			if found && f.server.development.observe().Active == 0 {
				return snapshotProductSubmissionCrash(t, f, run)
			}
		}
		assertProductSubmissionProgress(t, f)
		time.Sleep(25 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("actual sealed submission boundary was not reached")
	return productSubmissionCrash{}
}

func assertProductSubmissionProgress(t *testing.T, f *sessionFixture) {
	t.Helper()
	observation := f.server.development.observe()
	if observation.Active != 0 {
		return
	}
	for _, message := range []string{observation.LastError, observation.AdmissionError} {
		if message != "" && !strings.Contains(message, "submission takeover fault") {
			logProductCompletionDiagnostics(t, f, f.bundle)
			t.Fatal("execution stopped before the actual submission receipt", observation)
		}
	}
}

func snapshotProductSubmissionCrash(t *testing.T, f *sessionFixture, run string) productSubmissionCrash {
	t.Helper()
	// Refresh Flow after the owner read and executor drain. The original result
	// may have settled while the receipt was being validated.
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "seal-submission")
	if err != nil || source.Operation.State == "settled" {
		t.Fatal("fault missed the sealed submission boundary", source, err)
	}
	out := productSubmissionCrash{Source: source, Evidence: readProductSubmissionEvidence(t, f, run)}
	if out.Evidence.Models < 2 || out.Evidence.Tools != 1 || out.Evidence.Seals != 1 || out.Evidence.Result.Output == nil || out.Evidence.Result.Budget == nil {
		t.Fatal("actual model, Tool, terminal result and submission receipt are required", out.Evidence.Models, out.Evidence.Tools, out.Evidence.Seals)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, source.Request.Project, run).Scan(&out.Resources); err != nil {
		t.Fatal(err)
	}
	var artifacts, finalizations int
	if err := f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM studio_implementation_finalizations WHERE source_work_execution=?)`, run, run).Scan(&artifacts, &finalizations); err != nil || artifacts != 0 || finalizations != 0 {
		t.Fatal("submission crash already crossed Flow acceptance or finalization", artifacts, finalizations, err)
	}
	t.Logf("actual sealed submission retained: run=%s epoch=%d state=%s model_intents=%d tools=%d receipt=%x", run, source.Request.Epoch, source.RunState, out.Evidence.Models, out.Evidence.Tools, out.Evidence.Digest)
	return out
}

func readProductSubmissionEvidence(t *testing.T, f *sessionFixture, run string) productSubmissionEvidence {
	t.Helper()
	var out productSubmissionEvidence
	var found bool
	var err error
	out.Submission, out.Result, out.Digest, found, err = f.server.runtime.agents.store.ReadImplementationSubmissionResult(t.Context(), run)
	if err != nil || !found {
		t.Fatal("original sealed submission result is missing", found, err)
	}
	out.Manifest, err = f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", run)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT receipt FROM studio_implementation_submissions WHERE source_work_execution=?`, run).Scan(&out.Receipt); err != nil || sha256.Sum256(out.Receipt) != out.Digest {
		t.Fatal("owner reader did not return the original receipt digest", err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, out.Manifest.ID).Scan(&out.LoopResult); err != nil {
		t.Fatal(err)
	}
	var terminal studio.LoopResult
	if json.Unmarshal(out.LoopResult, &terminal) != nil || !reflect.DeepEqual(terminal, out.Result) {
		t.Fatal("owner reader did not return the durable original terminal result")
	}
	if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, out.Manifest.ID).Scan(&out.Budget); err != nil || !json.Valid(out.Budget) {
		t.Fatal("original accumulated usage is missing", err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='seal-submission'`, run).Scan(&out.Origin); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM studio_http_intents WHERE run_id=?),
(SELECT count(*) FROM studio_tool_calls WHERE run_id=?),
(SELECT count(*) FROM studio_process_calls WHERE run_id=?),
(SELECT count(*) FROM studio_implementation_submissions WHERE source_work_execution=?)`, out.Manifest.ID, out.Manifest.ID, out.Manifest.ID, run).Scan(&out.Models, &out.Tools, &out.Processes, &out.Seals); err != nil {
		t.Fatal(err)
	}
	return out
}

func reopenProductSubmission(t *testing.T, f *sessionFixture, before productSubmissionCrash, abortResult bool) {
	t.Helper()
	// Block only new Run insertion while inspecting the recovered source and its
	// protected handoff. Same-Run takeover updates its existing row. A real
	// finalizer later changes the index, so inspect it before releasing this fault.
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER submission_downstream_fault BEFORE INSERT ON flow_executions
BEGIN SELECT RAISE(ABORT,'submission takeover fault holding downstream admission'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	retained, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", before.Source.Request.RunID, "seal-submission")
	if err != nil || retained.RuntimeEpoch <= before.Source.RuntimeEpoch || retained.CurrentEpoch != before.Source.CurrentEpoch || retained.Operation.State == "settled" || !bytes.Equal(retained.Result, before.Source.Result) {
		t.Fatal("reopen did not preserve the original faulted owner state", retained, err)
	}
	triggers := []string{"submission_effect_fault"}
	if abortResult {
		triggers = append(triggers, "submission_result_fault")
	}
	for _, trigger := range triggers {
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER ` + trigger); err != nil {
			t.Fatal(err)
		}
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
}

func awaitProductSubmissionHandoff(t *testing.T, f *sessionFixture, before productSubmissionCrash) flow.ExecutionOperationSource {
	t.Helper()
	q := before.Source.Request
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		handoff, found := readProductSubmissionHandoff(t, f, q)
		if found && f.server.development.observe().Active == 0 {
			return assertProductSubmissionHandoff(t, f, before, handoff)
		}
		observation := f.server.development.observe()
		if observation.Active == 0 && observation.LastError != "" {
			logProductCompletionDiagnostics(t, f, f.bundle)
			t.Fatal("submission recovery execution failed", observation)
		}
		time.Sleep(25 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("ordinary wake did not accept the original submission and create its protected handoff")
	return flow.ExecutionOperationSource{}
}

type productSubmissionHandoff struct {
	Artifact, Resources, Digest []byte
	Claimed                     sql.NullString
}

func readProductSubmissionHandoff(t *testing.T, f *sessionFixture, q flow.ExecutionRequest) (productSubmissionHandoff, bool) {
	t.Helper()
	var out productSubmissionHandoff
	err := f.server.runtime.database.QueryRow(`SELECT a.payload,h.resources,h.submission_digest,h.claimed_run
FROM flow_development_handoffs h JOIN flow_artifacts a ON a.project=h.project AND a.producer_run_id=h.source_run AND a.output_port='submission'
WHERE h.project=? AND h.source_run=?`, q.Project, q.RunID).Scan(&out.Artifact, &out.Resources, &out.Digest, &out.Claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return out, true
}

func assertProductSubmissionHandoff(t *testing.T, f *sessionFixture, before productSubmissionCrash, handoff productSubmissionHandoff) flow.ExecutionOperationSource {
	t.Helper()
	q := before.Source.Request
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "seal-submission")
	if err != nil || source.Operation.State != "settled" || !reflect.DeepEqual(source.Request, q) {
		t.Fatal("handoff did not consume the original confirmed operation", source, err)
	}
	if handoff.Claimed.Valid || !bytes.Equal(handoff.Resources, before.Resources) || !bytes.Equal(handoff.Artifact, before.Evidence.Receipt) || !bytes.Equal(handoff.Digest, before.Evidence.Digest[:]) {
		t.Fatal("handoff changed original submission or released its resource protection", handoff.Claimed, string(handoff.Resources))
	}
	var handoffs int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_development_handoffs WHERE source_run=?`, q.RunID).Scan(&handoffs); err != nil || handoffs != 1 {
		t.Fatal("original submission handoff duplicated or missing", handoffs, err)
	}
	return source
}

func snapshotProductSubmissionWorkspace(t *testing.T, f *sessionFixture, manifest studio.RunManifest) productSubmissionWorkspace {
	t.Helper()
	var out productSubmissionWorkspace
	var err error
	out.Receipt, err = f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	out.Root, err = os.Stat(out.Receipt.Path)
	if err != nil {
		t.Fatal(err)
	}
	out.Index, err = os.ReadFile(filepath.Join(out.Receipt.GitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	out.Files = make(map[string][]byte)
	err = filepath.WalkDir(out.Receipt.Path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(out.Receipt.Path, path)
		if err != nil {
			return err
		}
		out.Files[filepath.ToSlash(relative)], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertProductSubmissionEvidence(t *testing.T, f *sessionFixture, before productSubmissionCrash) {
	t.Helper()
	q := before.Source.Request
	after := readProductSubmissionEvidence(t, f, q.RunID)
	if !reflect.DeepEqual(after, before.Evidence) {
		t.Fatal("submission recovery repeated or rewrote original model, Tool, receipt, manifest, terminal result or usage")
	}
	var runs, artifacts int
	if err := f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_execution_records WHERE project=? AND work_unit=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?)`, q.Project, q.WorkUnit, q.RunID).Scan(&runs, &artifacts); err != nil || runs != 1 || artifacts != 1 {
		t.Fatal("submission recovery created a new model Run or duplicate Artifact", runs, artifacts, err)
	}
	if productStageRun(t, f, flow.DevelopmentImplement) != q.RunID {
		t.Fatal("ordinary execution replaced the original Implement Run")
	}
}

func assertProductSubmissionAdmissionOrder(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) {
	t.Helper()
	q := source.Request
	var confirmation, claim int64
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND command_id=?`, q.RunID, "operation-effect-"+q.RunID).Scan(&confirmation); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.Epoch')=?`, q.RunID, source.CurrentEpoch).Scan(&claim); err != nil || confirmation >= claim {
		t.Fatal("ordinary Implement claim preceded original submission receipt confirmation", confirmation, claim, err)
	}
}

func assertProductSubmissionStoppedOrigin(t *testing.T, f *sessionFixture, before productSubmissionCrash) {
	t.Helper()
	q := before.Source.Request
	var state, token string
	var epoch int64
	var result, digest []byte
	if err := f.server.runtime.database.QueryRow(`SELECT state,epoch,claim_token,result,result_digest FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&state, &epoch, &token, &result, &digest); err != nil {
		t.Fatal(err)
	}
	if state != "suspended" || epoch != q.Epoch || token != q.ClaimToken {
		t.Fatal("owner receipt consumption rewrote or reclaimed the stopped Implement Run", state, epoch)
	}
	if !bytes.Equal(result, before.Source.Result) || !bytes.Equal(digest, before.Source.ResultDigest[:]) {
		t.Fatal("owner receipt consumption rewrote the original unknown Flow result or digest")
	}
	var claims int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.RunID')=?`, q.RunID, q.RunID).Scan(&claims); err != nil || claims != 1 {
		t.Fatal("stopped submission recovery admitted another Implement claim", claims, err)
	}
}

func readProductStoppedSubmissionAcceptance(t *testing.T, f *sessionFixture, before productSubmissionCrash) []byte {
	t.Helper()
	q := before.Source.Request
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, q.Project, "operation-result-"+q.RunID).Scan(&raw); err != nil {
		t.Fatal("ordinary wake did not persist the owner's separate result acceptance", err)
	}
	var accepted flow.ExecutionOperationResultReceipt
	if json.Unmarshal(raw, &accepted) != nil || accepted.Receipt != before.Evidence.Digest || !reflect.DeepEqual(accepted.Source.Request, q) {
		t.Fatal("accepted owner result did not authenticate the original submission")
	}
	if !bytes.Equal(accepted.Source.Result, before.Source.Result) || accepted.Source.ResultDigest != before.Source.ResultDigest {
		t.Fatal("owner acceptance lost the original stopped result")
	}
	if accepted.Result.Class != "success" || accepted.Result.EffectState != "settled" || accepted.Settlement.RunID != q.RunID || len(accepted.Settlement.Artifacts) != 1 {
		t.Fatal("owner acceptance did not produce exactly one source-bound result")
	}
	return raw
}

func assertProductStoppedSubmissionOrder(t *testing.T, f *sessionFixture, source flow.ExecutionRequest) {
	t.Helper()
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	var confirmation, claim int64
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND command_id=?`, source.RunID, "operation-result-"+source.RunID).Scan(&confirmation); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.RunID')=?`, finalizer, finalizer).Scan(&claim); err != nil || confirmation >= claim {
		t.Fatal("finalizer admission preceded acceptance of the stopped owner's receipt", confirmation, claim, err)
	}
}

func assertProductSubmissionWorkspace(t *testing.T, f *sessionFixture, manifest studio.RunManifest, before productSubmissionWorkspace, index bool) {
	t.Helper()
	after := snapshotProductSubmissionWorkspace(t, f, manifest)
	if after.Receipt != before.Receipt || !os.SameFile(after.Root, before.Root) || !reflect.DeepEqual(after.Files, before.Files) {
		t.Fatal("submission recovery replaced the owned allocation or changed original source files")
	}
	if index && !bytes.Equal(after.Index, before.Index) {
		t.Fatal("submission receipt replay changed the original Git index before finalization")
	}
}

func finishProductSubmission(t *testing.T, f *sessionFixture, before productSubmissionCrash, workspace productSubmissionWorkspace) {
	t.Helper()
	releaseProductSubmissionFinalizer(t, f)
	waitProductCompletion(t, f, f.bundle)
	receipt := assertProductSubmissionFinalization(t, f, before, workspace)
	charged := before
	charged.Evidence.Budget = productSubmissionFinalizedBudget(t, before.Evidence.Budget, receipt)
	assertProductSubmissionEvidence(t, f, charged)
	assertProductSubmissionWorkspace(t, f, before.Evidence.Manifest, workspace, false)
	// Duplicate ordinary delivery is allowed; it must not create a second model
	// execution, submission, finalization, Artifact or charge.
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	assertProductSubmissionEvidence(t, f, charged)
}

func releaseProductSubmissionFinalizer(t *testing.T, f *sessionFixture) {
	t.Helper()
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER submission_downstream_fault`); err != nil {
		t.Fatal(err)
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	deadline := time.Now().Add(20 * time.Second)
	for {
		observation := f.server.development.observe()
		if productStageRun(t, f, flow.DevelopmentFinalize) != "" && observation.AdmissionError == "" {
			break
		}
		if time.Now().After(deadline) || observation.LastError != "" {
			logProductCompletionDiagnostics(t, f, f.bundle)
			t.Fatal("ordinary wake did not admit the original submission's finalizer", observation)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func assertProductSubmissionFinalization(t *testing.T, f *sessionFixture, before productSubmissionCrash, workspace productSubmissionWorkspace) studio.ImplementationFinalizationReceipt {
	t.Helper()
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", finalizer, "finalize")
	if err != nil || source.RunState != "succeeded" || source.Request.Handoff == nil || source.Request.Handoff.SourceRun != before.Source.Request.RunID || source.Request.Handoff.SubmissionDigest != before.Evidence.Digest {
		t.Fatal("finalizer did not consume the original protected submission handoff", source, err)
	}
	var finalizations int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE source_work_execution=? AND state='completed'`, before.Source.Request.RunID).Scan(&finalizations); err != nil || finalizations != 1 {
		t.Fatal("original submission finalized more than once or failed to finalize", finalizations, err)
	}
	if parent := developmentGit(t, workspace.Receipt.Path, "rev-parse", "HEAD^"); parent != before.Evidence.Submission.SourceHead {
		t.Fatal("finalization created more than one implementation commit", parent)
	}
	if tree := developmentGit(t, workspace.Receipt.Path, "rev-parse", "HEAD^{tree}"); tree != before.Evidence.Submission.ProspectiveTree {
		t.Fatal("finalization changed the sealed implementation contents", tree)
	}
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT receipt FROM studio_implementation_finalizations WHERE finalization_run=?`, finalizer).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var receipt studio.ImplementationFinalizationReceipt
	if json.Unmarshal(raw, &receipt) != nil || receipt.SourceExecution != before.Source.Request.RunID || receipt.SourceAgentRun != before.Evidence.Manifest.ID || receipt.FinalizationRun != finalizer {
		t.Fatal("finalization receipt lost its original submission identity")
	}
	return receipt
}

func productSubmissionFinalizedBudget(t *testing.T, original []byte, receipt studio.ImplementationFinalizationReceipt) []byte {
	t.Helper()
	var budget studio.BudgetSummary
	if json.Unmarshal(original, &budget) != nil || receipt.Attempt != 1 || receipt.PriorWallUnknown {
		t.Fatal("expected one measured finalization of the original submission")
	}
	// New non-model work has its own measured cost. Recovery before that work
	// preserves the entire account; finalization adds only its recorded wall time.
	if receipt.WallMilliseconds > ^uint64(0)-budget.WallMilliseconds {
		t.Fatal("fixture finalization wall charge overflow")
	}
	budget.WallMilliseconds += receipt.WallMilliseconds
	raw, err := json.Marshal(budget)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
