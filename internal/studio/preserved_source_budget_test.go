package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func admittedPreservedBudgetFixture(t *testing.T) (*Store, RunManifest, LoopResult, PreservedSourceSeal) {
	t.Helper()
	s, c, seal := sealedNativeStudioFixture(t)
	admission := manifestFixture(t, s)
	admission.Origin.WorkExecution.ContextKey = "source-family"
	account := seal.Accounts[0]
	project := admission.Origin.WorkExecution.Project
	workflow := admission.Origin.WorkExecution.WorkflowRun
	link, err := s.LinkPreservedSourceAccounting(t.Context(), PreservedSourceAccountingCommand{Source: c.Source, Command: "budget-link", Project: project, Workflow: workflow, SourceWorkflow: account.Workflow, SealDigest: c.Digest}, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	admission.Origin.WorkExecution.PreservedSource = &PreservedSourceBinding{Source: c.Source, SourceWorkflow: account.Workflow, AccountingIdentity: account.Identity, WorkspaceExecution: seal.Workspaces[0].Execution, AccountingContext: admission.Origin.WorkExecution.ContextKey, SealDigest: c.Digest, AccountingDigest: link.Digest, ConnectionDigest: sha256.Sum256([]byte("fixture authenticated Flow connection"))}
	m, loop := admitWorkflowBudgetLoop(t, s, admission)
	if m.Admission.PreservedSource == nil || loop.Budget.PreservedSource == nil || loop.Budget.Identity != account.Identity {
		t.Fatal("current admission did not consume native cumulative account")
	}
	return s, m, loop, seal
}

func TestPreservedSourceCurrentBudgetAdmissionUsesOriginalIdentityOnce(t *testing.T) {
	s, m, loop, seal := admittedPreservedBudgetFixture(t)
	if m.ID == AgentRunID(seal.Accounts[0].Head) {
		t.Fatal("old native AgentRun identity reused")
	}
	if loop.Budget.ReasoningTokens != nil || loop.Budget.CostMicros != nil {
		t.Fatal("original unknown meter dimensions became zero")
	}
	loop.Budget.InputTokens = 9
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	budget := assertWorkflowTokens(t, s, m.Admission.Origin.WorkExecution.WorkflowRun, 9, 0)
	if budget.Identity == "" {
		t.Fatal("source accounting aggregate unavailable")
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_runs WHERE run_id=?`, seal.Accounts[0].Head).Scan(&count); err != nil || count != 0 {
		t.Fatal("source admission manufactured old lifecycle", count, err)
	}
}

func TestPreservedSourceIndependentModelContextDoesNotTakeSourceAccountHead(t *testing.T) {
	s, first, _, seal := admittedPreservedBudgetFixture(t)
	material, err := CaptureCrewMaterial(first.Admission.Crew, first.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(first.Admission.Origin.WorkExecution)
	var detached WorkExecutionRequest
	if err = json.Unmarshal(raw, &detached); err != nil {
		t.Fatal(err)
	}
	detached.SelectedSession, detached.SelectionCommand, detached.SessionPreparation = "", "", ""
	detached.SelectionRevision = 0
	detached.SessionHandoffDigest = [32]byte{}
	c := AdmissionCommand{Lane: first.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &detached}, Crew: material, Execution: first.Admission.Execution, ContextView: first.Admission.ContextView, Budget: first.Admission.Budget}
	q := c.Origin.WorkExecution
	q.WorkUnit, q.RunID, q.SessionPurpose, q.ContextKey = "independent-review", "independent-review-run", "review:other", "review:other"
	q.Material.WorkUnit = json.RawMessage(`{"ID":"independent-review"}`)
	q.PreservedSource = first.Admission.Origin.WorkExecution.PreservedSource
	second, loop := admitWorkflowBudgetLoop(t, s, c)
	if second.Admission.PreservedSource != nil || loop.Budget.PreservedSource != nil || loop.Budget.Identity == seal.Accounts[0].Identity {
		t.Fatal("independent context took original source account")
	}
	var heads int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_budget_accounts WHERE head IN (?,?)`, first.ID, second.ID).Scan(&heads); err != nil || heads != 2 {
		t.Fatal("parallel model heads serialized", heads, err)
	}
}

func TestPreservedSourceLateContributionRebasesCurrentUsageAndKeepsSession(t *testing.T) {
	s, m, loop, seal := admittedPreservedBudgetFixture(t)
	loop.Budget.InputTokens = 9
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	// A focused native-account observation reducer check; provider dispatch and
	// receipt authenticity are covered by source-reader/native runtime fixtures.
	next := seal
	next.Accounts = append([]PreservedSourceAccount(nil), seal.Accounts...)
	next.Accounts[0].Summary.InputTokens = 11
	next.Accounts[0].Summary.Unsettled = []string{"native-source-usage-unknown"}
	raw, _ := json.Marshal(next.Accounts[0].Summary)
	next.Accounts[0].Digest = sha256.Sum256(raw)
	c := PreservedSourceCommand{Source: seal.Source, Command: "native-account-observation", Path: seal.Path, Digest: sha256.Sum256([]byte("account observation fixture"))}
	if err := s.persistPreservedSourceObservation(t.Context(), c, next); err != nil {
		t.Fatal(err)
	}
	if err := s.persistPreservedSourceObservation(t.Context(), c, next); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokens(t, s, m.Admission.Origin.WorkExecution.WorkflowRun, 20, 0)
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokens(t, s, m.Admission.Origin.WorkExecution.WorkflowRun, 20, 0)
	current, err := s.Manifest(t.Context(), m.Admission.Lane, m.ID)
	if err != nil || current.Digest != m.Digest || current.Admission.Session != m.Admission.Session {
		t.Fatal("native source reconciliation mutated current Session/manifest", err)
	}
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		var raw []byte
		if e := tx.QueryRowContext(t.Context(), `SELECT summary FROM studio_budget_accounts WHERE identity=?`, loop.Budget.Identity).Scan(&raw); e != nil {
			return e
		}
		var budget BudgetSummary
		if e := json.Unmarshal(raw, &budget); e != nil {
			return e
		}
		if len(budget.Unsettled) != 1 || budget.PreservedSource.AccountDigest != next.Accounts[0].Digest {
			t.Fatal("late native unknown usage lost")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// This account-projection fixture stores the original owner's authenticated
// snapshot; linking and subsequent refresh use the normal accounting owners.
func preservedPolicyBudgetFixture(t *testing.T, debit bool) (*Store, RunManifest, LoopResult, PreservedSourceSeal) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "preserved-policy.sqlite"))
	m, loop := admitWorkflowBudgetLoop(t, s, manifestFixture(t, s))
	meter := nativeProjectionMeter("source-worker", "")
	meter.Usage.Input.Value, meter.Usage.Output.Value = nil, nil
	summary := BudgetSummary{Identity: "source-account", Steps: 1, InvocationMeters: []InvocationMeterReceipt{meter}}
	if debit {
		summary.ModelRetryCharges = []modelRetryCharge{{Invocation: meter.Invocation, Tokens: 25, Basis: "retry"}}
	}
	raw, _ := json.Marshal(summary)
	account := PreservedSourceAccount{Project: "p", Workflow: "source-workflow", Identity: summary.Identity, Head: "source-head", Summary: summary, Digest: sha256.Sum256(raw)}
	seal := PreservedSourceSeal{Source: "policy-source", Path: filepath.Join(t.TempDir(), "unopened-original.sqlite"), Digest: sha256.Sum256([]byte("source fingerprint")), Accounts: []PreservedSourceAccount{account}, Evidence: []PreservedSourceEvidence{{Kind: "native_budget_account", Identity: account.Identity, Digest: account.Digest, Raw: raw}}}
	encoded, _ := json.Marshal(seal)
	if _, err := s.db.Exec(`INSERT INTO studio_preserved_sources VALUES(?,?,?,?,?)`, seal.Source, seal.Path, "seal", `{}`, encoded); err != nil {
		t.Fatal(err)
	}
	link := PreservedSourceAccountingCommand{Source: seal.Source, Command: "link", Project: "p", Workflow: "workflow", SourceWorkflow: account.Workflow, SealDigest: seal.Digest}
	if _, err := s.LinkPreservedSourceAccounting(t.Context(), link, func(context.Context, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	return s, m, loop, seal
}

func TestPreservedWorkflowPolicyIgnoresUnverifiedStoredTokenCounter(t *testing.T) {
	for _, debit := range []bool{false, true} {
		t.Run(map[bool]string{false: "unknown", true: "retry-debit"}[debit], func(t *testing.T) {
			s, m, loop, _ := preservedPolicyBudgetFixture(t, debit)
			// An obsolete derived scalar is never evidence of actual usage or policy debit.
			if _, err := s.db.Exec(`UPDATE studio_preserved_source_accounts SET budget=json_set(budget,'$.TokenUsed',99) WHERE project='p' AND workflow='workflow'`); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
					t.Fatal(err)
				}
				if debit {
					assertWorkflowTokenUsage(t, s, "workflow", 25)
				} else {
					assertWorkflowTokenUnknown(t, s, "workflow")
				}
				public := assertWorkflowTokens(t, s, "workflow", 0, 0)
				if !public.Input.Unknown || !public.Output.Unknown || public.UnknownUsage != 1 {
					t.Fatal("preserved source uncertainty was erased", public)
				}
			}
		})
	}
}

func TestPreservedWorkflowPolicyRequiresExactSourceEvidence(t *testing.T) {
	for _, damage := range []string{"head", "missing_evidence", "digest", "public_budget"} {
		t.Run(damage, func(t *testing.T) {
			s, m, loop, seal := preservedPolicyBudgetFixture(t, true)
			switch damage {
			case "head":
				seal.Accounts[0].Head = "different-head"
			case "missing_evidence":
				seal.Evidence = nil
			case "digest":
				seal.Evidence[0].Raw = []byte(`{}`)
			case "public_budget":
				if _, err := s.db.Exec(`UPDATE studio_preserved_source_accounts SET budget=json_set(budget,'$.Budget.InputTokens',17)`); err != nil {
					t.Fatal(err)
				}
			}
			raw, _ := json.Marshal(seal)
			if _, err := s.db.Exec(`UPDATE studio_preserved_sources SET seal=? WHERE source=?`, raw, seal.Source); err != nil {
				t.Fatal(err)
			}
			err := s.recordBudget(t.Context(), m.ID, *loop.Budget)
			if damage == "digest" || damage == "public_budget" {
				if !errors.Is(err, ErrConflict) {
					t.Fatal("invalid preserved source accepted", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				assertWorkflowTokenUnknown(t, s, "workflow")
			}
		})
	}
}

func TestWorkflowPolicyCurrentAccountTakesPreservedIdentityOnce(t *testing.T) {
	s, m, loop, seal := preservedPolicyBudgetFixture(t, true)
	// A current owner contribution replaces the preserved identity, while the
	// original source remains retained and a separate native account stays present.
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		budget := publicExecutionBudget(*loop.Budget)
		budget.Identity = seal.Accounts[0].Identity
		return persistWorkflowBudget(t.Context(), tx, m.ID, *budget, new(uint64(7)))
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
			t.Fatal(err)
		}
		assertWorkflowTokenUsage(t, s, "workflow", 7)
		var raw []byte
		if err := s.db.QueryRow(`SELECT totals FROM studio_workflow_budget_totals WHERE project='p' AND workflow='workflow'`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var totals workflowBudgetTotals
		if json.Unmarshal(raw, &totals) != nil || totals.Accounts != 2 || totals.TokenAccounts != 2 {
			t.Fatal("preserved duplicate changed native account count", totals)
		}
	}
}

func TestPreservedObservationUpdatesAllSourceWorkflowsBeforeTargetFold(t *testing.T) {
	s, _, _, seal := preservedPolicyBudgetFixture(t, true)
	second := seal.Accounts[0]
	second.Workflow, second.Identity, second.Head = "second-source-workflow", "second-source-account", "second-source-head"
	second.Summary.Identity = second.Identity
	raw, _ := json.Marshal(second.Summary)
	second.Digest = sha256.Sum256(raw)
	seal.Accounts = append(seal.Accounts, second)
	seal.Evidence = append(seal.Evidence, PreservedSourceEvidence{Kind: "native_budget_account", Identity: second.Identity, Digest: second.Digest, Raw: raw})
	encoded, _ := json.Marshal(seal)
	if _, err := s.db.Exec(`UPDATE studio_preserved_sources SET seal=? WHERE source=?`, encoded, seal.Source); err != nil {
		t.Fatal(err)
	}
	link := PreservedSourceAccountingCommand{Source: seal.Source, Command: "second-link", Project: "p", Workflow: "workflow", SourceWorkflow: second.Workflow, SealDigest: seal.Digest}
	if _, err := s.LinkPreservedSourceAccounting(t.Context(), link, func(context.Context, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for i := range seal.Accounts {
		account := &seal.Accounts[i]
		account.Summary.InvocationMeters[0].Usage.Input.Value = new(uint64(9))
		raw, _ := json.Marshal(account.Summary)
		account.Digest = sha256.Sum256(raw)
		seal.Evidence[i].Digest, seal.Evidence[i].Raw = account.Digest, raw
	}
	command := PreservedSourceCommand{Source: seal.Source, Command: "both-workflows-changed", Path: seal.Path, Digest: sha256.Sum256([]byte("next source observation"))}
	for range 2 {
		if err := s.persistPreservedSourceObservation(t.Context(), command, seal); err != nil {
			t.Fatal("target fold saw a partially applied source observation", err)
		}
		assertWorkflowTokenUsage(t, s, "workflow", 50)
		assertWorkflowTokens(t, s, "workflow", 18, 0)
	}
}
