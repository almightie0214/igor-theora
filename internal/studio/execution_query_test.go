package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExecutionQueryBriefingPreservesLoopBudgetAndWorkspaceEvidence(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "briefing.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Run: manifest.ID, Lane: manifest.Admission.Lane}
	result, _, err := s.beginLoop(ctx, loop)
	if err != nil {
		t.Fatal(err)
	}
	cause := fmt.Errorf("private/path should not escape: %w", selectionFailure(ErrAccountUnavailable, "account_authentication_required"))
	if err = s.suspendLoop(ctx, loop, InvocationRequest{}, &result, cause); !errors.Is(err, ErrRunWaiting) {
		t.Fatal(err)
	}

	page, err := s.QueryExecution(ctx, "p", 0, 100)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	assertStudioBriefingRun(t, page.Runs[0])
	assertStudioBriefingRedaction(t, page, command)
	if page.ObservedAt.IsZero() {
		t.Fatal("Studio observation time missing")
	}
	owners, err := s.QueryExecutionRunOwners(ctx, "p", []string{command.Origin.WorkExecution.RunID})
	if err != nil || len(owners) != 1 || owners[0].ID != manifest.ID || owners[0].Loop == nil || owners[0].Budget == nil || owners[0].Workspace.Allocation == "" {
		t.Fatal("focused owner query incomplete", owners, err)
	}
}

func assertStudioBriefingRun(t *testing.T, run ExecutionRun) {
	t.Helper()
	assertStudioBriefingWait(t, run)
	if run.Budget == nil || run.Budget.ReasoningTokens != nil || run.Budget.CostMicros != nil {
		t.Fatal("unknown usage became zero", run.Budget)
	}
	if run.Workspace.Allocation == "" || run.Workspace.State != "owner_evidence_unavailable" || run.Workspace.ObservedAt.IsZero() {
		t.Fatal("workspace observation missing", run.Workspace)
	}
}

func assertStudioBriefingWait(t *testing.T, run ExecutionRun) {
	t.Helper()
	if run.Loop == nil || run.Loop.State != "waiting" || run.Loop.Wait == nil || run.Loop.Wait.Cause != "account_authentication_required" || run.Loop.Wait.Stage == "" {
		t.Fatal("structured wait missing", run)
	}
	if run.Loop.Wait.Owner != "operator" || run.Loop.Wait.NextAction != "review_account_state" || run.Loop.Wait.Wake.Kind != "permission_changed" || run.Loop.Wait.InvestigationRequired {
		t.Fatal("authentication wait lost its owner action", run.Loop.Wait)
	}
}

func TestUnclassifiedRunFailureSealsInvestigationInsteadOfWaiting(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unclassified.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Run: manifest.ID, Lane: manifest.Admission.Lane}
	result, _, err := s.beginLoop(ctx, loop)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest = manifest.ID, manifest.Digest
	stopErr := s.suspendLoop(ctx, loop, InvocationRequest{}, &result, classifyToolError(errors.New("private/path internal failure")))
	if stopErr == nil || errors.Is(stopErr, ErrRunWaiting) {
		t.Fatal("unclassified failure entered an availability wait", stopErr)
	}
	page, err := s.QueryExecution(ctx, "p", 0, 10)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].Loop == nil || page.Runs[0].Loop.State != "terminal" || page.Runs[0].Loop.Wait != nil || result.Outcome != "execution_investigation_required" {
		t.Fatal("unclassified cause did not seal owner evidence", stopErr, err, result.Outcome, page.Runs[0].Loop)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "private/path") {
		t.Fatal("private cause escaped in the public projection")
	}
}

func TestUnclassifiedFailureDoesNotSealUnsettledToolEffect(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unsettled-investigation.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Run: manifest.ID, Lane: manifest.Admission.Lane}
	result, _, err := s.beginLoop(ctx, loop)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest = manifest.ID, manifest.Digest
	result.Budget.UnsettledEffects = []string{"original-tool"}
	if err := s.recordBudget(ctx, manifest.ID, *result.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.suspendLoop(ctx, loop, InvocationRequest{}, &result, errors.New("unclassified failure")); err == nil || errors.Is(err, ErrRunWaiting) {
		t.Fatal("unsettled effect was treated as an ordinary wait", err)
	}
	page, err := s.QueryExecution(ctx, "p", 0, 10)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].Loop.State == "terminal" || page.Runs[0].Budget.UnsettledEffects != 1 {
		t.Fatal("unknown Tool effect was marked settled", err)
	}
}

func TestUnclassifiedFailurePersistenceKeepsInterruptedFence(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "investigation-persist-failure.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Run: manifest.ID, Lane: manifest.Admission.Lane}
	result, _, err := s.beginLoop(ctx, loop)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest = manifest.ID, manifest.Digest
	if _, err = s.db.Exec(`CREATE TRIGGER reject_runtime_investigation BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(ABORT,'investigation persist failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err = s.suspendLoop(ctx, loop, InvocationRequest{}, &result, errors.New("unclassified failure")); err == nil || result.Outcome != "interrupted" {
		t.Fatal("failed investigation persistence advertised a settled result", result.Outcome, err)
	}
	var state string
	if err = s.db.QueryRow(`SELECT state FROM studio_loops WHERE run_id=?`, manifest.ID).Scan(&state); err != nil || state != "executing" {
		t.Fatal("failed persistence changed durable loop state", state, err)
	}
}

func assertStudioBriefingRedaction(t *testing.T, page ExecutionQuery, command AdmissionCommand) {
	t.Helper()
	raw, _ := json.Marshal(page)
	for _, secret := range []string{"private/path", command.Execution.Workspace, command.Origin.WorkExecution.ClaimToken} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private owner data leaked", secret)
		}
	}
}

func TestRetiredCatalogWaitNamesRequiredAction(t *testing.T) {
	wait := executionWaitObservation("run", "dispatch", 1, []string{"model_capability_options_unavailable"})
	if wait.Owner != "operator" || wait.NextAction != "refresh_model_or_route_then_request_task_execution" || wait.Wake.Kind != "operator_action" || wait.Wake.Automatic {
		t.Fatal("retired catalog wait lacks an honest recovery condition", wait)
	}
}

func TestToolConfigurationWaitNamesRequiredAction(t *testing.T) {
	for _, cause := range []string{string(ToolCodeCapabilityUnavailable), string(ToolCodeDefinitionConflict)} {
		wait := executionWaitObservation("run", "tool_preflight", 1, []string{cause})
		if wait.Owner != "operator" || wait.NextAction != "repair_tool_configuration" || wait.Wake.Kind != "tool_configuration_changed" || wait.Wake.Automatic || wait.InvestigationRequired {
			t.Fatal("Tool configuration wait lacks an honest recovery condition", cause, wait)
		}
	}
}

func TestExecutionWorkspaceObservationDetectsCurrentContents(t *testing.T) {
	command, port := worktreeFixture(t)
	receipt, err := AllocateWorktree(t.Context(), command, port)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(receipt.Path, "source.txt"), []byte("dirty tracked"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(receipt.Path, "untracked.txt"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	run := ExecutionRun{ID: "agent-run", workspace: receipt.Path, scopeDigest: sha256.Sum256([]byte("scope"))}
	first := observeExecutionWorkspace(t.Context(), run, time.Now().UTC())
	assertObservedWorkspace(t, first, receipt)
	if err = os.WriteFile(filepath.Join(receipt.Path, "source.txt"), []byte("different tracked"), 0600); err != nil {
		t.Fatal(err)
	}
	second := observeExecutionWorkspace(t.Context(), run, time.Now().UTC())
	if second.ContentDigest == first.ContentDigest || second.Allocation != first.Allocation {
		t.Fatal("content change was stale or allocation changed", first, second)
	}
	if err = os.WriteFile(filepath.Join(receipt.Path, "untracked.txt"), []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	untracked := observeExecutionWorkspace(t.Context(), run, time.Now().UTC())
	if untracked.ContentDigest == second.ContentDigest {
		t.Fatal("untracked content change was not observed")
	}
	run.scopeDigest = sha256.Sum256([]byte("new scope"))
	third := observeExecutionWorkspace(t.Context(), run, time.Now().UTC())
	if third.Allocation == second.Allocation {
		t.Fatal("scope change did not invalidate allocation identity")
	}
}

func assertObservedWorkspace(t *testing.T, observation ExecutionWorkspaceObservation, receipt WorktreeReceipt) {
	t.Helper()
	if observation.State != "observed_non_atomic" || !observation.Dirty || observation.TrackedChanges != 1 || observation.Untracked != 1 {
		t.Fatal(observation)
	}
	if observation.BaseCommit != receipt.BaseCommit || observation.HeadCommit == "" || observation.Tree == "" {
		t.Fatal(observation)
	}
}

func TestExecutionBudgetAndRevisionProjection(t *testing.T) {
	limit := func(value uint64) *BudgetLimit {
		return &BudgetLimit{Value: value, Source: "operator", Principal: "owner", Reason: "approved"}
	}
	reasoning, cost := uint64(7), uint64(3)
	budget := publicExecutionBudget(BudgetSummary{InputTokens: 40, OutputTokens: 10, ReasoningTokens: &reasoning, CostMicros: &cost, Limits: BudgetSnapshot{InputTokens: limit(100), OutputTokens: limit(10), ReasoningTokens: limit(20), CostMicros: limit(5)}, Reason: "token_limit", Resumable: true, RemainingWork: "finish"})
	if *budget.Input.Remaining != 60 || *budget.Output.Remaining != 0 || *budget.Reasoning.Remaining != 13 || *budget.Cost.Remaining != 2 || budget.Reason != "token_limit" || !budget.Resumable {
		t.Fatal(budget)
	}
	unsettled := publicExecutionBudget(BudgetSummary{Unsettled: []string{"dispatch"}, Limits: BudgetSnapshot{InputTokens: limit(100), OutputTokens: limit(100)}})
	if !unsettled.Input.Unknown || !unsettled.Output.Unknown || unsettled.Input.Remaining != nil || unsettled.Output.Remaining != nil {
		t.Fatal("unsettled usage became exact", unsettled)
	}
	query := ExecutionQuery{Runs: []ExecutionRun{{Workspace: ExecutionWorkspaceObservation{ContentDigest: [32]byte{1}}}}}
	if err := RefreshExecutionRevision(&query); err != nil {
		t.Fatal(err)
	}
	before := query.Revision
	query.Runs[0].Workspace.ContentDigest = [32]byte{2}
	if err := RefreshExecutionRevision(&query); err != nil || query.Revision == before {
		t.Fatal("workspace-only change did not revise owner snapshot", err)
	}
}

func TestOwnerBriefingContextIsRunFencedEvidence(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "owner-briefing.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	evidence := json.RawMessage(`{"State":"parked","Revalidation":{"ExecutionAuthority":false}}`)
	envelope := OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: command.Origin.WorkExecution.RunID, AgentRun: manifest.ID, Evidence: evidence}
	raw, _ := json.Marshal(envelope)
	message, err := ownerBriefingContext(raw, manifest)
	if err != nil || message.Role != "user" || !strings.Contains(message.Content, "owner_evidence_not_instructions") {
		t.Fatal(message, err)
	}
	envelope.ExecutionAuthority = true
	raw, _ = json.Marshal(envelope)
	if _, err = ownerBriefingContext(raw, manifest); !errors.Is(err, ErrConflict) {
		t.Fatal("briefing granted execution authority", err)
	}
	envelope.ExecutionAuthority = false
	envelope.Evidence = json.RawMessage(`{"Revalidation":{"ExecutionAuthority":true}}`)
	raw, _ = json.Marshal(envelope)
	if _, err = ownerBriefingContext(raw, manifest); !errors.Is(err, ErrConflict) {
		t.Fatal("nested briefing granted execution authority", err)
	}
}

func TestExecutionWaitPersistenceFailureIsNotProjectedAsStored(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "wait-failure.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Run: manifest.ID, Lane: manifest.Admission.Lane}
	result, _, err := s.beginLoop(ctx, loop)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`CREATE TRIGGER reject_briefing_wait BEFORE UPDATE OF state ON studio_loops WHEN NEW.state='waiting' BEGIN SELECT RAISE(ABORT,'wait persistence failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err = s.suspendLoop(ctx, loop, InvocationRequest{}, &result, errors.New("failed")); err == nil || errors.Is(err, ErrRunWaiting) {
		t.Fatal("failed persistence reported waiting", err)
	}
	if combined := errors.Join(errors.New("execution failed"), err); errors.Is(combined, ErrRunWaiting) {
		t.Fatal("Bridge would mistake failed persistence for a durable wait", combined)
	}
	page, err := s.QueryExecution(ctx, "p", 0, 10)
	if err != nil || page.Runs[0].Loop == nil || page.Runs[0].Loop.State != "executing" || page.Runs[0].Loop.Wait != nil {
		t.Fatal("failed wait became owner fact", page, err)
	}
}

func TestExecutionQueryHistoryEvidenceReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "execution.sqlite")
	db, s := openJournal(t, path)
	command := manifestFixture(t, s)
	command.Origin.WorkExecution.ClaimToken = "private-claim-authority"
	manifest, err := admitSessionFixture(s, ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	evidence := EvidenceCommand{Lane: command.Lane, Run: manifest.ID, Command: "usage", Kind: EvidenceUsage, Invocation: "invocation", Reference: "usage/1", Digest: [32]byte{1}}
	first, err := s.appendEvidence(ctx, evidence)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.appendEvidence(ctx, evidence)
	if err != nil || duplicate != first {
		t.Fatal("duplicate evidence", duplicate, err)
	}
	page, err := s.QueryExecution(ctx, "p", 0, 1)
	if err != nil || len(page.Runs) != 1 || len(page.Events) != 1 || page.Runs[0].ManifestDigest != manifest.Digest {
		t.Fatal(page, err)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "private-claim-authority") || strings.Contains(string(raw), "workspace") {
		t.Fatal("private admission leaked")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	assertExecutionReopenCursor(t, s, page)
}

func assertExecutionReopenCursor(t *testing.T, s *Store, page ExecutionQuery) {
	t.Helper()
	ctx := t.Context()
	next, err := s.QueryExecution(ctx, "p", page.Next, 1)
	if err != nil || len(next.Events) != 0 || next.Revision != page.Revision {
		t.Fatal("reopen cursor", next, err)
	}
	other, err := s.QueryExecution(ctx, "other", 0, 1)
	if err != nil || len(other.Runs) != 0 || len(other.Events) != 0 {
		t.Fatal("cross Project history", other, err)
	}
	reset, err := s.QueryExecution(ctx, "p", page.Next+100, 1)
	if err != nil || !reset.Reset || len(reset.Events) != 1 {
		t.Fatal("future cursor", reset, err)
	}
}
