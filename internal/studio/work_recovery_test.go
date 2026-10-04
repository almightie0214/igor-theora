package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func recoveryBinding(q WorkExecutionRequest) WorkRecoveryBinding {
	return WorkRecoveryBinding{Project: q.Project, Goal: q.Goal, Task: q.Task, SourceWorkUnit: q.WorkUnit, SourceRun: q.RunID, Sources: []WorkRecoverySource{{WorkUnit: q.WorkUnit, Runs: []string{q.RunID}}}, DecisionID: "recovery-decision"}
}

func recoveryCommand(t *testing.T, old RunManifest, crew CrewMaterial) AdmissionCommand {
	t.Helper()
	q := *old.Admission.Origin.WorkExecution
	binding := recoveryBinding(q)
	q.WorkUnit, q.RunID = "fresh-implementation", "fresh-run"
	q.Checkpoint, q.ReplacedRuns, q.ContinuationRun = nil, nil, ""
	q.FreshRecovery = &binding
	q.Material = cloneTaskMaterial(q.Material)
	q.Material.WorkUnit = json.RawMessage(`{"ID":"fresh-implementation"}`)
	return AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: crew, Execution: ExecutionScope{Workspace: "fresh-workspace", ScopeDigest: [32]byte{1}}, ContextView: "fresh-context", Budget: old.Admission.Budget}
}

func TestWorkRecoveryMissingManifestRequiresOwnerAbsence(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "recovery.sqlite"))
	c := manifestFixture(t, s)
	b := recoveryBinding(*c.Origin.WorkExecution)
	evidence, err := s.QueryWorkRecovery(t.Context(), b)
	if err != nil || !evidence.FreshEligible || evidence.Continuation != nil || evidence.AccountingObserved {
		t.Fatal("verified absence did not allow fresh admission", evidence, err)
	}
	orphan, _ := json.Marshal(DispatchEvidence{Operation: CallOperation{Binding: CallBinding{Project: b.Project, RunID: b.SourceRun, AgentRun: "orphan"}}})
	if _, err = s.db.Exec(`INSERT INTO studio_http_intents VALUES('orphan','{"Kind":"studio","Project":"p","Studio":{"AgentRun":"orphan","Execution":"orphan","Epoch":1,"ClaimToken":"orphan"}}','orphan',?)`, orphan); err != nil {
		t.Fatal(err)
	}
	evidence, err = s.QueryWorkRecovery(t.Context(), b)
	if err != nil || evidence.FreshEligible || evidence.Blocker == "" {
		t.Fatal("orphan invocation became zero usage", evidence, err)
	}
	b.SourceWorkUnit, b.SourceRun, b.Sources = "unrelated", "unrelated-run", []WorkRecoverySource{{WorkUnit: "unrelated", Runs: []string{"unrelated-run"}}}
	if other, err := s.QueryWorkRecovery(t.Context(), b); err != nil || !other.FreshEligible {
		t.Fatal("orphan blocked unrelated work", other, err)
	}
}

func TestWorkRecoveryFreshAccountCannotResetOrRaiseLimits(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	c := recoveryCommand(t, old, fix.Crew)
	if _, err := admitSessionFixture(s, t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("generic admission accepted unsealed recovery", err)
	}
	for _, reference := range []string{"", "new-reference"} {
		changed := c
		changed.Budget.OutputTokens = &BudgetLimit{Value: 1000, Source: "policy", Principal: "operator", Reason: "increase"}
		request := *c.Origin.WorkExecution
		request.BudgetReference = reference
		changed.Origin.WorkExecution = &request
		if _, err := s.AdmitFreshWork(t.Context(), changed); !errors.Is(err, ErrConflict) {
			t.Fatal("fresh recovery raised cumulative limits", reference, err)
		}
	}
	c.Origin.WorkExecution.BudgetReference = "new-reference"
	next, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, fresh, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
	if err != nil || !fresh || result.Budget.Identity != terminal.Budget.Identity || result.Budget.InputTokens != 123 || result.Budget.ApprovalReference != terminal.Budget.ApprovalReference {
		t.Fatal("fresh workspace lost cumulative accounting", result, err)
	}
	if next.Admission.Execution.Workspace == old.Admission.Execution.Workspace || next.Admission.Origin.WorkExecution.ContinuationRun != "" {
		t.Fatal("fresh workspace carried continuation")
	}
	replayed, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil || !reflect.DeepEqual(next, replayed) {
		t.Fatal("dispatch invalidated admission replay", replayed, err)
	}
}

func TestWorkRecoveryEarlierAdmissionSurvivesMissingLatestManifest(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	c := recoveryCommand(t, old, fix.Crew)
	b := c.Origin.WorkExecution.FreshRecovery
	b.SourceRun = "latest-never-admitted"
	b.Sources[0].Runs = []string{b.SourceRun, old.Admission.Origin.WorkExecution.RunID}
	slices.Sort(b.Sources[0].Runs)
	evidence, err := s.QueryWorkRecovery(t.Context(), *b)
	if err != nil || !evidence.FreshEligible || !evidence.AccountingObserved || evidence.Continuation != nil {
		t.Fatal("lost older source accounting", evidence, err)
	}
	m, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil || result.Budget.Identity != terminal.Budget.Identity || result.Budget.InputTokens != 123 {
		t.Fatal("missing latest manifest erased older charge", result, err)
	}
}

func TestWorkRecoveryRejectsUnsafeAccountingAndForgedLineage(t *testing.T) {
	for _, damage := range []string{"cross-task", "omitted-run", "unknown-effect", "unknown-meter", "pending-dispatch", "orphan-account", "missing-account"} {
		t.Run(damage, func(t *testing.T) {
			s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
			c := recoveryCommand(t, old, fix.Crew)
			if err := damageRecoverySource(s, c, old, terminal, damage); err != nil {
				t.Fatal(err)
			}
			if _, err := s.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
				t.Fatal("unsafe source accepted", err)
			}
		})
	}
}

func TestWorkRecoveryRetainedNativeHistoryDoesNotHoldAccount(t *testing.T) {
	for _, history := range []string{"unfinished", "native-effect"} {
		t.Run(history, func(t *testing.T) {
			s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
			c := recoveryCommand(t, old, fix.Crew)
			if err := damageRecoverySource(s, c, old, terminal, history); err != nil {
				t.Fatal(err)
			}
			var before, after []byte
			query := `SELECT result FROM studio_loops WHERE run_id=?`
			if history == "native-effect" {
				query = `SELECT receipt FROM studio_process_calls WHERE run_id=?`
			}
			if err := s.db.QueryRow(query, old.ID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			// Current Flow/native authority separately proves physical retirement.
			// An unfinished historical result or receipt is not that authority.
			if _, err := s.AdmitFreshWork(t.Context(), c); err != nil {
				t.Fatal("retained history blocked fresh account admission", err)
			}
			if err := s.db.QueryRow(query, old.ID).Scan(&after); err != nil || !bytes.Equal(before, after) {
				t.Fatal("fresh admission changed original history", err)
			}
		})
	}
}

func damageRecoverySource(s *Store, c AdmissionCommand, old RunManifest, terminal LoopResult, damage string) error {
	switch damage {
	case "cross-task":
		c.Origin.WorkExecution.FreshRecovery.Task = "other-task"
		return nil
	case "omitted-run":
		b := c.Origin.WorkExecution.FreshRecovery
		b.SourceRun, b.Sources[0].Runs = "missing", []string{"missing"}
		return nil
	case "unfinished":
		_, err := s.db.Exec(`UPDATE studio_loops SET result=NULL WHERE run_id=?`, old.ID)
		return err
	case "unknown-effect":
		terminal.Budget.UnsettledEffects = []string{"effect"}
	case "unknown-meter":
		terminal.Budget.Limits.CostMicros = &BudgetLimit{Value: 1, Source: "policy", Principal: "operator", Reason: "cap"}
		terminal.Budget.CostMicros = nil
	case "native-effect":
		raw, _ := json.Marshal(processReceipt{Run: old.ID, Call: "call", Status: ToolEffectUnknown})
		_, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,'call',?)`, old.ID, raw)
		return err
	case "pending-dispatch":
		raw, _ := json.Marshal(DispatchEvidence{Operation: CallOperation{Binding: CallBinding{Project: "p", RunID: old.Admission.Origin.WorkExecution.RunID, AgentRun: string(old.ID)}}})
		_, err := s.db.Exec(`INSERT INTO studio_http_intents VALUES('pending',(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'))) FROM studio_runs WHERE run_id=?),'pending',?)`, old.ID, raw)
		return err
	case "orphan-account":
		_, err := s.db.Exec(`UPDATE studio_budget_accounts SET head='missing'`)
		return err
	case "missing-account":
		_, err := s.db.Exec(`DELETE FROM studio_budget_accounts`)
		return err
	default:
		return errors.New("unknown recovery damage")
	}
	raw, _ := json.Marshal(terminal)
	_, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID)
	return err
}

func TestWorkRecoveryFreshAdmissionAndConcurrentHeadClaim(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "fresh.sqlite"))
	base := manifestFixture(t, s)
	c := recoveryCommand(t, RunManifest{Admission: AdmissionSnapshot{Lane: base.Lane, Origin: base.Origin, Budget: base.Budget}}, base.Crew)
	prepareFreshRecoverySession(t, s, &c)
	first, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	q := *c.Origin.WorkExecution
	q.RunID = "concurrent-fresh-run"
	c.Origin.WorkExecution = &q
	second, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan bool, 2)
	var wg sync.WaitGroup
	for _, m := range []RunManifest{first, second} {
		wg.Go(func() {
			_, fresh, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
			results <- fresh && err == nil
		})
	}
	wg.Wait()
	close(results)
	winners := 0
	for result := range results {
		if result {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("account head acquired %d times", winners)
	}
}

func TestWorkRecoveryContinuationPreservesSealedAccount(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	c := recoveryCommand(t, old, fix.Crew)
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = fresh.ID, fresh.Digest, "budget_exhausted"
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	q := *c.Origin.WorkExecution
	q.RunID, q.ContinuationRun = "continued-fresh", q.RunID
	q.ContextSourceRun = q.ContinuationRun
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	q.TaskGraph = json.RawMessage(`{}`)
	if _, err := CaptureWorkExecutionRequest(q); err != nil {
		t.Fatal("continuation lost carried recovery provenance", err)
	}
	c.Origin.WorkExecution = &q
	if _, err := s.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("fresh admission accepted workspace continuation", err)
	}
	next, err := s.AdmitWorkContinuation(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	continued, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
	if err != nil || continued.Budget.Identity != terminal.Budget.Identity || continued.Budget.InputTokens != 123 {
		t.Fatal("continuation reset recovered account", continued, err)
	}
}

func TestWorkRecoveryValidWorkspacePrefersContinuation(t *testing.T) {
	s, old, _, _ := workspaceSessionFixture(t)
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: old.ID, Lane: old.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = old.ID, old.Digest, "budget_exhausted"
	result.Progress = ProgressCheckpoint{Report: "preserve the verified work"}
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	evidence, err := s.QueryWorkRecovery(t.Context(), recoveryBinding(*old.Admission.Origin.WorkExecution))
	if err != nil || !evidence.FreshEligible || evidence.Continuation == nil || evidence.Continuation.ID != old.ID {
		t.Fatal("valid retained workspace was not exposed", evidence, err)
	}
	s.Shutdown()
	if _, err := s.QueryWorkRecovery(t.Context(), recoveryBinding(*old.Admission.Origin.WorkExecution)); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unavailable owner became fresh eligibility", err)
	}
}

func TestWorkRecoveryRetainsFixAccountAndBudgetWait(t *testing.T) {
	s, fix, _, original := fixFixture(t, "original_implementer_resume")
	old, err := s.AdmitFix(t.Context(), fix)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: old.ID, Lane: old.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = old.ID, old.Digest, "submitted"
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	c := recoveryCommand(t, old, fix.Crew)
	c.Origin.WorkExecution.Material.Inputs = map[string]InputMaterial{}
	c.Origin.WorkExecution.Inputs = json.RawMessage(`{}`)
	next, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil || budgetIdentity(next.Admission) != original.Budget.Identity {
		t.Fatal("Fix source lost inherited account", next, err)
	}
	result.Budget.Limits.InputTokens = &BudgetLimit{Value: 123, Source: "policy", Principal: "operator", Reason: "cap"}
	if err = s.recordBudget(t.Context(), old.ID, *result.Budget); err != nil {
		t.Fatal(err)
	}
	evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err != nil || evidence.FreshEligible || evidence.Blocker != "studio_budget_exhausted" {
		t.Fatal("exhausted allowance was replenished", evidence, err)
	}
}
