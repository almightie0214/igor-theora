package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

const workflowBudgetSchema = `
CREATE TABLE IF NOT EXISTS studio_workflow_budget_accounts (
 project TEXT NOT NULL, workflow TEXT NOT NULL, identity TEXT NOT NULL,
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id), budget BLOB NOT NULL,
 PRIMARY KEY(project,workflow,identity)
);
CREATE TABLE IF NOT EXISTS studio_workflow_budget_totals (
 project TEXT NOT NULL, workflow TEXT NOT NULL, totals BLOB NOT NULL,
 PRIMARY KEY(project,workflow)
);
`

// Contributions replace cumulative budget accounts, not individual invocations.
// A successor workflow inherits each reused account once; the old workflow's
// observation remains frozen. These projections confer no budget authority.
type workflowBudgetTotals struct {
	Worker, Supervisor             workflowUsageTotals
	Input, Output, Reasoning, Cost uint64
	UnknownReasoning, UnknownCost  uint64
	UnknownUsage, UnsettledEffects uint64
	Accounts, TokenAccounts        uint64
	TokenUsed                      uint64
}

type workflowBudgetRecord struct {
	Budget    ExecutionBudgetObservation
	TokenUsed *uint64
}

func workflowTokenUsage(ctx context.Context, tx *sql.Tx, project, workflow string) (string, *uint64, error) {
	if !validKey(project) || !validKey(workflow) {
		return "", nil, ErrConflict
	}
	var raw []byte
	var accounts uint64
	if err := tx.QueryRowContext(ctx, `SELECT totals,(SELECT count(*) FROM (SELECT identity FROM studio_workflow_budget_accounts WHERE project=? AND workflow=? UNION SELECT identity FROM studio_preserved_source_accounts WHERE project=? AND workflow=?)) FROM studio_workflow_budget_totals WHERE project=? AND workflow=?`, project, workflow, project, workflow, project, workflow).Scan(&raw, &accounts); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, budgetplan.ErrUnknown
		}
		return "", nil, err
	}
	var totals workflowBudgetTotals
	if err := json.Unmarshal(raw, &totals); err != nil {
		return "", nil, err
	}
	if accounts == 0 || accounts != totals.Accounts || totals.TokenAccounts != totals.Accounts || totals.UnsettledEffects != 0 || workflowDimensionUnknown(totals.Supervisor[0]) || workflowDimensionUnknown(totals.Supervisor[1]) || totals.Supervisor[0].Known > totals.Input || totals.Supervisor[1].Known > totals.Output {
		return "", nil, budgetplan.ErrUnknown
	}
	used := totals.TokenUsed
	account := budgetplan.Digest(struct{ Project, Workflow string }{project, workflow})
	return account, &used, nil
}

func persistWorkflowBudget(ctx context.Context, tx *sql.Tx, run AgentRunID, budget ExecutionBudgetObservation, tokenUsed *uint64) error {
	var project, workflow string
	err := tx.QueryRowContext(ctx, `SELECT s.project,s.workflow FROM studio_session_attempts a
 JOIN studio_sessions s ON s.id=a.session_id WHERE a.run_id=?`, run).Scan(&project, &workflow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // Unbound historical evidence is unavailable, never inferred.
	}
	if err != nil {
		return err
	}
	if err = validateWorkflowBudgetCoverage(ctx, tx, project, workflow); err != nil {
		return err
	}
	next := workflowBudgetRecord{Budget: budget, TokenUsed: tokenUsed}
	budgetRaw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_workflow_budget_accounts VALUES(?,?,?,?,?)
 ON CONFLICT(project,workflow,identity) DO UPDATE SET run_id=excluded.run_id,budget=excluded.budget`, project, workflow, budget.Identity, run, budgetRaw); err != nil {
		return err
	}
	return refreshWorkflowBudgetTotals(ctx, tx, project, workflow)
}

// Preserve established membership-count coverage before any owner upsert can
// mask missing evidence. Values still come from current account records; stale
// policy counters do not invalidate otherwise complete membership.
func validateWorkflowBudgetCoverage(ctx context.Context, tx *sql.Tx, project, workflow string) error {
	var raw []byte
	var accounts uint64
	err := tx.QueryRowContext(ctx, `SELECT (SELECT totals FROM studio_workflow_budget_totals WHERE project=? AND workflow=?),
 (SELECT count(*) FROM (SELECT identity FROM studio_workflow_budget_accounts WHERE project=? AND workflow=?
 UNION SELECT identity FROM studio_preserved_source_accounts WHERE project=? AND workflow=?))`, project, workflow, project, workflow, project, workflow).Scan(&raw, &accounts)
	if err != nil {
		return err
	}
	if len(raw) == 0 && accounts == 0 {
		return nil
	}
	var totals workflowBudgetTotals
	if json.Unmarshal(raw, &totals) != nil || totals.Accounts == 0 || totals.Accounts != accounts {
		return budgetplan.ErrUnknown
	}
	return nil
}

// Recompute the derived total from current indexed account projections. Unlike
// subtracting a newly interpreted prior contribution, this also replaces stale
// totals without changing original meters, receipts or frozen workflow records.
func refreshWorkflowBudgetTotals(ctx context.Context, tx *sql.Tx, project, workflow string) error {
	rows, err := tx.QueryContext(ctx, `SELECT identity,budget,'','' FROM studio_workflow_budget_accounts WHERE project=? AND workflow=?
 UNION ALL SELECT p.identity,p.budget,p.source,p.native_head FROM studio_preserved_source_accounts p
 WHERE p.project=? AND p.workflow=? AND NOT EXISTS(SELECT 1 FROM studio_workflow_budget_accounts n
 WHERE n.project=p.project AND n.workflow=p.workflow AND n.identity=p.identity)`, project, workflow, project, workflow)
	if err != nil {
		return err
	}
	defer rows.Close()
	var totals workflowBudgetTotals
	sources := make(map[string]PreservedSourceSeal)
	for rows.Next() {
		var identity, source, head string
		var raw []byte
		var record workflowBudgetRecord
		if err = rows.Scan(&identity, &raw, &source, &head); err != nil {
			return err
		}
		if json.Unmarshal(raw, &record) != nil || identity == "" || record.Budget.Identity != identity {
			return ErrConflict
		}
		if source != "" {
			seal, found := sources[source]
			if !found {
				seal, err = latestPreservedSourceTx(ctx, tx, source)
				if err != nil || seal.Source != source {
					return errors.Join(ErrConflict, err)
				}
				sources[source] = seal
			}
			record.TokenUsed, err = preservedWorkflowTokenUsage(seal, project, head, record.Budget)
			if err != nil {
				return err
			}
		}
		if err = replaceWorkflowBudgetTotals(&totals, workflowBudgetTotals{}, workflowBudgetContribution(record)); err != nil {
			return err
		}
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	raw, err := json.Marshal(totals)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_workflow_budget_totals VALUES(?,?,?)
 ON CONFLICT(project,workflow) DO UPDATE SET totals=excluded.totals`, project, workflow, raw)
	return err
}

func workflowBudgetContribution(record workflowBudgetRecord) workflowBudgetTotals {
	b := record.Budget
	out := workflowBudgetTotals{Input: b.InputTokens, Output: b.OutputTokens,
		Worker: workflowUsageContribution(b.Worker), Supervisor: workflowUsageContribution(b.Supervisor),
		Reasoning: b.Reasoning.Used, Cost: b.Cost.Used,
		UnknownUsage: uint64(b.UnknownUsage), UnsettledEffects: uint64(b.UnsettledEffects), Accounts: 1, TokenAccounts: 1}
	if used, ok := workflowTokenContribution(b, record.TokenUsed); ok {
		out.TokenUsed = used
	} else {
		out.TokenAccounts = 0
	}
	if b.ReasoningTokens == nil || b.Reasoning.Unknown {
		out.UnknownReasoning = 1
	}
	if b.CostMicros == nil || b.Cost.Unknown {
		out.UnknownCost = 1
	}
	return out
}

func workflowTokenContribution(b ExecutionBudgetObservation, used *uint64) (uint64, bool) {
	if used == nil {
		return 0, false
	}
	if b.Supervisor == nil {
		return *used, true
	}
	s := b.Supervisor
	valid := s.Input.Unknown == 0 && s.Output.Unknown == 0 && s.Input.Inclusion == "total" && s.Output.Inclusion == "total" && s.Input.Known <= b.InputTokens && s.Output.Known <= b.OutputTokens
	return *used, valid
}

func replaceWorkflowBudgetTotals(total *workflowBudgetTotals, old, next workflowBudgetTotals) error {
	for _, value := range []struct {
		total     *uint64
		old, next uint64
	}{
		{&total.Input, old.Input, next.Input}, {&total.Output, old.Output, next.Output},
		{&total.Reasoning, old.Reasoning, next.Reasoning}, {&total.Cost, old.Cost, next.Cost},
		{&total.UnknownReasoning, old.UnknownReasoning, next.UnknownReasoning}, {&total.UnknownCost, old.UnknownCost, next.UnknownCost},
		{&total.UnknownUsage, old.UnknownUsage, next.UnknownUsage}, {&total.UnsettledEffects, old.UnsettledEffects, next.UnsettledEffects},
		{&total.Accounts, old.Accounts, next.Accounts}, {&total.TokenAccounts, old.TokenAccounts, next.TokenAccounts},
		{&total.TokenUsed, old.TokenUsed, next.TokenUsed},
	} {
		if err := replaceWorkflowCounter(value.total, value.old, value.next); err != nil {
			return err
		}
	}
	if err := replaceWorkflowUsage(&total.Worker, old.Worker, next.Worker); err != nil {
		return err
	}
	return replaceWorkflowUsage(&total.Supervisor, old.Supervisor, next.Supervisor)
}

func publicWorkflowBudget(workflow string, totals workflowBudgetTotals) *ExecutionBudgetObservation {
	out := &ExecutionBudgetObservation{Identity: workflow, MeterStatus: "workflow_totals",
		Worker: publicWorkflowUsage(totals.Worker), Supervisor: publicWorkflowUsage(totals.Supervisor),
		InputTokens: totals.Input, OutputTokens: totals.Output, UnknownUsage: int(totals.UnknownUsage), UnsettledEffects: int(totals.UnsettledEffects)}
	out.Input = ExecutionBudgetLimitObservation{Used: totals.Input, Unknown: totals.UnknownUsage != 0 || workflowDimensionUnknown(totals.Worker[0]) || workflowDimensionUnknown(totals.Supervisor[0])}
	out.Output = ExecutionBudgetLimitObservation{Used: totals.Output, Unknown: totals.UnknownUsage != 0 || workflowDimensionUnknown(totals.Worker[1]) || workflowDimensionUnknown(totals.Supervisor[1])}
	out.Reasoning = ExecutionBudgetLimitObservation{Used: totals.Reasoning, Unknown: totals.UnknownReasoning != 0}
	out.Cost = ExecutionBudgetLimitObservation{Used: totals.Cost, Unknown: totals.UnknownCost != 0}
	if totals.UnknownReasoning == 0 {
		out.ReasoningTokens = new(totals.Reasoning)
	}
	if totals.UnknownCost == 0 {
		out.CostMicros = new(totals.Cost)
	}
	// Accounts retain their individual approvals in the detail projection.
	// Their ceilings do not form a new combined allowance for this workflow.
	return out
}

// QueryWorkflowBudgets reads one small total per explicit current workflow.
// Missing totals mean unavailable history, never a zero-use reconstruction.
func (s *Store) QueryWorkflowBudgets(ctx context.Context, project string, workflows []string) (out map[string]*ExecutionBudgetObservation, err error) {
	if !validKey(project) {
		return nil, ErrConflict
	}
	for _, workflow := range workflows {
		if !validKey(workflow) {
			return nil, ErrConflict
		}
	}
	wanted, err := json.Marshal(workflows)
	if err != nil {
		return nil, err
	}
	out = make(map[string]*ExecutionBudgetObservation, len(workflows))
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT b.workflow,b.totals FROM json_each(?) wanted
 JOIN studio_workflow_budget_totals b ON b.project=? AND b.workflow=wanted.value`, string(wanted), project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var workflow string
			var raw []byte
			if err := rows.Scan(&workflow, &raw); err != nil {
				return err
			}
			var totals workflowBudgetTotals
			if err := json.Unmarshal(raw, &totals); err != nil {
				return err
			}
			out[workflow] = publicWorkflowBudget(workflow, totals)
		}
		return rows.Err()
	})
	return out, err
}

type WorkflowBudgetAccount struct {
	Run    AgentRunID
	Budget ExecutionBudgetObservation
}

type WorkflowBudgetDetails struct {
	Accounts []WorkflowBudgetAccount
	Next     string
	More     bool
}

// QueryWorkflowBudgetAccounts is explicit, keyset-paged detail. Approvals and
// exact latest account heads remain available without expanding current status.
func (s *Store) QueryWorkflowBudgetAccounts(ctx context.Context, project, workflow, after string, limit int) (out WorkflowBudgetDetails, err error) {
	if !validKey(project) || !validKey(workflow) || limit < 1 || limit > MaxQueryEntries {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT identity,run_id,budget FROM studio_workflow_budget_accounts
 WHERE project=? AND workflow=? AND identity>? ORDER BY identity LIMIT ?`, project, workflow, after, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item WorkflowBudgetAccount
			var identity string
			var raw []byte
			if err := rows.Scan(&identity, &item.Run, &raw); err != nil {
				return err
			}
			if len(out.Accounts) == limit {
				out.More = true
				break
			}
			var record workflowBudgetRecord
			if err := json.Unmarshal(raw, &record); err != nil || record.Budget.Identity == "" {
				if err == nil {
					err = budgetplan.ErrUnknown
				}
				return err
			}
			item.Budget = record.Budget
			out.Accounts = append(out.Accounts, item)
			out.Next = identity
		}
		return rows.Err()
	})
	return out, err
}
