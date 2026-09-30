package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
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
