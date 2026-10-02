package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestWorkflowBudgetReplacesCumulativeAccountsAcrossAttempts(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "workflow-budget.sqlite"))
	c := manifestFixture(t, s)
	c.Origin.WorkExecution.BudgetReference = "approved-allowance"
	c.Budget.InputTokens = &BudgetLimit{Value: 1000, Source: "owner", Principal: "operator", Reason: "approved"}
	first, loop := admitWorkflowBudgetLoop(t, s, c)
	loop.Budget.InputTokens, loop.Budget.OutputTokens = 100, 20
	loop.Budget.ReasoningTokens, loop.Budget.CostMicros = new(uint64(5)), new(uint64(7))
	loop.Budget.KnownReasoningTokens = 5
	if err := s.recordBudget(t.Context(), first.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(t.Context(), &loop); err != nil {
		t.Fatal(err)
	}
	c.Origin.WorkExecution.RunID = "second-attempt"
	c.Budget.PreviousRun = first.ID
	second, next := admitWorkflowBudgetLoop(t, s, c)
	next.Budget.InputTokens, next.Budget.OutputTokens = 150, 30
	if err := s.recordBudget(t.Context(), second.ID, *next.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.recordBudget(t.Context(), second.ID, *next.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokens(t, s, "workflow", 150, 30)
	if err := s.saveLoop(t.Context(), &next); err != nil {
		t.Fatal(err)
	}
	c.Origin.WorkExecution.RunID, c.Origin.WorkExecution.WorkflowRun = "successor-attempt", "successor-workflow"
	c.Budget.PreviousRun = second.ID
	successor, last := admitWorkflowBudgetLoop(t, s, c)
	assertWorkflowTokens(t, s, "successor-workflow", 150, 30)
	last.Budget.InputTokens = 180
	if err := s.recordBudget(t.Context(), successor.ID, *last.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokens(t, s, "workflow", 150, 30)
	assertWorkflowTokens(t, s, "successor-workflow", 180, 30)
	assertWorkflowBudgetApproval(t, s)
	if err := s.recordBudget(t.Context(), second.ID, *next.Budget); err == nil {
		t.Fatal("prior budget head changed aggregate after transfer")
	}
}

func assertWorkflowBudgetApproval(t *testing.T, s *Store) {
	t.Helper()
	details, err := s.QueryWorkflowBudgetAccounts(t.Context(), "p", "successor-workflow", "", 10)
	if err != nil || len(details.Accounts) != 1 {
		t.Fatal(details, err)
	}
	budget := details.Accounts[0].Budget
	if budget.ApprovalReference != "approved-allowance" || budget.Input.Approved == nil || *budget.Input.Approved != 1000 || budget.Input.Remaining == nil || *budget.Input.Remaining != 820 {
		t.Fatal("head transfer changed approval or reset consumption", budget)
	}
}

func TestWorkflowBudgetTotalsPreserveUnknownsAndIgnoreHistory(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "workflow-unknown.sqlite"))
	c := manifestFixture(t, s)
	first, loop := admitWorkflowBudgetLoop(t, s, c)
	loop.Budget.InputTokens = 11
	loop.Budget.Unsettled, loop.Budget.UnsettledEffects = []string{"call"}, []string{"process"}
	if err := s.recordBudget(t.Context(), first.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokenUnknown(t, s, "workflow")
	c.Origin.WorkExecution.WorkUnit, c.Origin.WorkExecution.RunID, c.Origin.WorkExecution.SessionPurpose = "second", "second", "review:second"
	c.Origin.WorkExecution.Material.WorkUnit = json.RawMessage(`{"ID":"second"}`)
	second, other := admitWorkflowBudgetLoop(t, s, c)
	other.Budget.InputTokens, other.Budget.OutputTokens = 7, 3
	other.Budget.ReasoningTokens, other.Budget.CostMicros = new(uint64(2)), new(uint64(4))
	if err := s.recordBudget(t.Context(), second.ID, *other.Budget); err != nil {
		t.Fatal(err)
	}
	current := assertWorkflowTokens(t, s, "workflow", 18, 3)
	if current.ReasoningTokens != nil || current.CostMicros != nil || current.UnknownUsage != 1 || current.UnsettledEffects != 1 {
		t.Fatal("unknown meter/effect became confirmed", current)
	}
	loop.Budget.Unsettled, loop.Budget.UnsettledEffects = nil, nil
	loop.Budget.ReasoningTokens, loop.Budget.CostMicros = new(uint64(5)), new(uint64(9))
	if err := s.recordBudget(t.Context(), first.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	confirmed := assertWorkflowTokens(t, s, "workflow", 18, 3)
	if confirmed.ReasoningTokens == nil || *confirmed.ReasoningTokens != 7 || confirmed.CostMicros == nil || *confirmed.CostMicros != 13 || confirmed.UnknownUsage != 0 || confirmed.UnsettledEffects != 0 {
		t.Fatal("confirmed usage did not replace unknown contribution", confirmed)
	}
	assertWorkflowTokenUsage(t, s, "workflow", 0)
	assertWorkflowBudgetHistoryIndependent(t, s, first, confirmed)
}

func assertWorkflowTokenUnknown(t *testing.T, s *Store, workflow string) {
	t.Helper()
	err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		_, _, err := workflowTokenUsage(t.Context(), tx, "p", workflow)
		return err
	})
	if !errors.Is(err, budgetplan.ErrUnknown) {
		t.Fatal("unknown workflow usage became allocatable", err)
	}
}

func TestWorkflowTokenContributionIncludesModelRetryDebit(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(fmt.Sprint("unknown=", unknown), func(t *testing.T) {
			meter := nativeProjectionMeter("worker", "")
			if unknown {
				meter.Usage.Input.Value, meter.Usage.Output.Value = nil, nil
			}
			budget := BudgetSummary{InvocationMeters: []InvocationMeterReceipt{meter}, ModelRetryCharges: []modelRetryCharge{{Invocation: meter.Invocation, Tokens: 25, Basis: "retry"}}}
			used, samples, err := tokenUsage(budget)
			if err != nil || used == nil || *used != 25 || unknown && len(samples) != 0 {
				t.Fatal(used, samples, err)
			}
			public := publicExecutionBudget(budget)
			if unknown && (!public.Input.Unknown || !public.Output.Unknown || public.UnknownUsage == 0) {
				t.Fatal("retry debit replaced unknown provider usage", public)
			}
			record := workflowBudgetRecord{Budget: *public, TokenUsed: used}
			contribution := workflowBudgetContribution(record)
			if contribution.TokenAccounts != 1 || contribution.TokenUsed != 25 {
				t.Fatal("workflow contribution dropped model retry debit", contribution)
			}
		})
	}
}

func assertWorkflowTokenUsage(t *testing.T, s *Store, workflow string, want uint64) {
	t.Helper()
	err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		account, used, err := workflowTokenUsage(t.Context(), tx, "p", workflow)
		if err != nil {
			return err
		}
		if account == "" || used == nil || *used != want {
			t.Fatalf("workflow token observation reset or changed identity: %q %v", account, used)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertWorkflowBudgetHistoryIndependent(t *testing.T, s *Store, first RunManifest, before *ExecutionBudgetObservation) {
	t.Helper()
	details, err := s.QueryWorkflowBudgetAccounts(t.Context(), "p", "workflow", "", 1)
	if err != nil || len(details.Accounts) != 1 || !details.More {
		t.Fatal(details, err)
	}
	next, err := s.QueryWorkflowBudgetAccounts(t.Context(), "p", "workflow", details.Next, 1)
	if err != nil || len(next.Accounts) != 1 || next.More || details.Accounts[0].Budget.Identity == next.Accounts[0].Budget.Identity {
		t.Fatal(next, err)
	}
	seedLargeCurrentStudioHistory(t, s, first)
	after := assertWorkflowTokens(t, s, "workflow", 18, 3)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("historical payload changed workflow total", before, after)
	}
	assertWorkflowTokenCoverageMismatch(t, s)
	raw, err := json.Marshal(after)
	if err != nil || len(raw) > 4096 {
		t.Fatal("workflow response exceeds constant bound", len(raw), err)
	}
	if _, err := s.db.Exec(`DELETE FROM studio_workflow_budget_totals WHERE project='p' AND workflow='workflow'`); err != nil {
		t.Fatal(err)
	}
	missing, err := s.QueryWorkflowBudgets(t.Context(), "p", []string{"workflow"})
	if err != nil || len(missing) != 0 {
		t.Fatal("missing total reconstructed account history", missing, err)
	}
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		_, _, err := workflowTokenUsage(t.Context(), tx, "p", "workflow")
		return err
	})
	if !errors.Is(err, budgetplan.ErrUnknown) {
		t.Fatal("missing workflow total became zero usage", err)
	}
	assertWorkflowBudgetIndex(t, s)
}

func assertWorkflowTokenCoverageMismatch(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`DELETE FROM studio_workflow_budget_accounts WHERE project='p' AND workflow='workflow' AND identity=(SELECT min(identity) FROM studio_workflow_budget_accounts WHERE project='p' AND workflow='workflow')`); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokenUnknown(t, s, "workflow")
}

func assertWorkflowBudgetIndex(t *testing.T, s *Store) {
	t.Helper()
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN SELECT b.workflow,b.totals FROM json_each(?) wanted
 JOIN studio_workflow_budget_totals b ON b.project=? AND b.workflow=wanted.value`, `["workflow"]`, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	indexed := false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, "SCAN b") {
			t.Fatal("workflow budget query scans account history", detail)
		}
		indexed = indexed || strings.Contains(detail, "SEARCH b USING INDEX")
	}
	if err := rows.Err(); err != nil || !indexed {
		t.Fatal("workflow budget query does not use current identity index", err)
	}
}

func TestWorkflowBudgetUpdateRollsBackWithAccounting(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "workflow-atomic.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Budget.InputTokens = 23
	if _, err := s.db.Exec(`CREATE TRIGGER reject_workflow_total BEFORE UPDATE ON studio_workflow_budget_totals BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.recordBudget(t.Context(), m.ID, *r.Budget); err == nil {
		t.Fatal("failed workflow projection did not roll back accounting write")
	}
	assertWorkflowTokens(t, s, "workflow", 0, 0)
	current, err := s.QueryCurrentExecutionRuns(t.Context(), "p", []string{c.Origin.WorkExecution.RunID})
	if err != nil || len(current) != 1 || current[0].Budget.InputTokens != 0 {
		t.Fatal("failed aggregate left per-attempt write committed", current, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_workflow_total`); err != nil {
		t.Fatal(err)
	}
	if err := s.recordBudget(t.Context(), m.ID, *r.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokens(t, s, "workflow", 23, 0)
}

func assertWorkflowTokens(t *testing.T, s *Store, workflow string, input, output uint64) *ExecutionBudgetObservation {
	t.Helper()
	current, err := s.QueryWorkflowBudgets(t.Context(), "p", []string{workflow})
	if err != nil || current[workflow] == nil {
		t.Fatal(current, err)
	}
	budget := current[workflow]
	if budget.InputTokens != input || budget.OutputTokens != output {
		t.Fatal("cumulative account double-counted or reset", budget)
	}
	return budget
}

func admitWorkflowBudgetLoop(t *testing.T, s *Store, c AdmissionCommand) (RunManifest, LoopResult) {
	t.Helper()
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.Outcome, r.ManifestDigest = m.ID, "success", m.Digest
	return m, r
}

func TestWorkflowBudgetRefreshReplacesStalePolicyTotals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow-retry-debit.sqlite")
	_, s := openJournal(t, path)
	m, loop := admitWorkflowBudgetLoop(t, s, manifestFixture(t, s))
	meter := nativeProjectionMeter("abandoned-worker", "")
	meter.Usage.Input.Value, meter.Usage.Output.Value = nil, nil
	loop.Budget.InvocationMeters = []InvocationMeterReceipt{meter}
	loop.Budget.ModelRetryCharges = []modelRetryCharge{{Invocation: meter.Invocation, Tokens: 25, Basis: "retry"}}
	loop.Budget.Steps = 1
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	// Only the derived projection is stale; original meters and policy charge remain intact.
	if _, err := s.db.Exec(`UPDATE studio_workflow_budget_totals SET totals=json_set(totals,'$.TokenAccounts',0,'$.TokenUsed',0) WHERE project='p' AND workflow='workflow'`); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	for range 2 {
		if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
			t.Fatal("normal owner refresh could not replace stale totals", err)
		}
		assertWorkflowTokenUsage(t, s, "workflow", 25)
		public := assertWorkflowTokens(t, s, "workflow", 0, 0)
		if !public.Input.Unknown || !public.Output.Unknown || public.UnknownUsage == 0 {
			t.Fatal("policy charge manufactured actual provider usage", public)
		}
	}
	loop.Budget.UnsettledEffects = []string{"unsettled-tool"}
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokenUnknown(t, s, "workflow")
	loop.Budget.UnsettledEffects = nil
	loop.Budget.ModelRetryCharges = nil
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	assertWorkflowTokenUnknown(t, s, "workflow")
}

func TestWorkflowBudgetSaveDoesNotEraseMissingAccountCoverage(t *testing.T) {
	for _, damage := range []string{"missing-account-same", "missing-account-other", "missing-total"} {
		t.Run(damage, func(t *testing.T) {
			_, s := openJournal(t, filepath.Join(t.TempDir(), "coverage.sqlite"))
			c := manifestFixture(t, s)
			first, firstLoop := admitWorkflowBudgetLoop(t, s, c)
			firstLoop.Budget.InvocationMeters = []InvocationMeterReceipt{nativeProjectionMeter("worker", "")}
			if err := s.recordBudget(t.Context(), first.ID, *firstLoop.Budget); err != nil {
				t.Fatal(err)
			}
			c.Origin.WorkExecution.WorkUnit, c.Origin.WorkExecution.RunID, c.Origin.WorkExecution.SessionPurpose = "second", "second", "review:second"
			c.Origin.WorkExecution.Material.WorkUnit = json.RawMessage(`{"ID":"second"}`)
			second, secondLoop := admitWorkflowBudgetLoop(t, s, c)
			if damage == "missing-total" {
				if _, err := s.db.Exec(`DELETE FROM studio_workflow_budget_totals WHERE project='p' AND workflow='workflow'`); err != nil {
					t.Fatal(err)
				}
			} else if _, err := s.db.Exec(`DELETE FROM studio_workflow_budget_accounts WHERE project='p' AND workflow='workflow' AND identity=?`, firstLoop.Budget.Identity); err != nil {
				t.Fatal(err)
			}
			run, budget := second.ID, *secondLoop.Budget
			if damage == "missing-account-same" {
				run, budget = first.ID, *firstLoop.Budget
			}
			var before []byte
			if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&before); err != nil {
				t.Fatal(err)
			}
			budget.WallMilliseconds++
			if err := s.recordBudget(t.Context(), run, budget); !errors.Is(err, budgetplan.ErrUnknown) {
				t.Fatal("owner save erased missing account evidence", err)
			}
			var after []byte
			if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&after); err != nil || string(before) != string(after) {
				t.Fatal("coverage failure did not roll back accounting", err)
			}
			assertWorkflowTokenUnknown(t, s, "workflow")
		})
	}
}
