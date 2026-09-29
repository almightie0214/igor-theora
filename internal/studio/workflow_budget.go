package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"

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
	WorkerInput, WorkerOutput      uint64
	UnknownReasoning, UnknownCost  uint64
	UnknownUsage, UnsettledEffects uint64
	Accounts, TokenAccounts        uint64
}

func workflowTokenUsage(ctx context.Context, tx *sql.Tx, project, workflow string) (string, *uint64, error) {
	if !validKey(project) || !validKey(workflow) {
		return "", nil, ErrConflict
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT totals FROM studio_workflow_budget_totals WHERE project=? AND workflow=?`, project, workflow).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, budgetplan.ErrUnknown
		}
		return "", nil, err
	}
	var totals workflowBudgetTotals
	if err := json.Unmarshal(raw, &totals); err != nil {
		return "", nil, err
	}
	var accounts uint64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_workflow_budget_accounts WHERE project=? AND workflow=?`, project, workflow).Scan(&accounts); err != nil {
		return "", nil, err
	}
	if accounts == 0 || accounts != totals.Accounts || totals.TokenAccounts != totals.Accounts || totals.UnsettledEffects != 0 {
		return "", nil, budgetplan.ErrUnknown
	}
	if math.MaxUint64-totals.WorkerInput < totals.WorkerOutput {
		return "", nil, budgetplan.ErrUnknown
	}
	used := totals.WorkerInput + totals.WorkerOutput
	account := budgetplan.Digest(struct{ Project, Workflow string }{project, workflow})
	return account, &used, nil
}

func persistWorkflowBudget(ctx context.Context, tx *sql.Tx, run AgentRunID, budget ExecutionBudgetObservation) error {
	var project, workflow string
	err := tx.QueryRowContext(ctx, `SELECT s.project,s.workflow FROM studio_session_attempts a
 JOIN studio_sessions s ON s.id=a.session_id WHERE a.run_id=?`, run).Scan(&project, &workflow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // Unbound historical evidence is unavailable, never inferred.
	}
	if err != nil {
		return err
	}
	var prior ExecutionBudgetObservation
	found, err := readWorkflowBudgetJSON(ctx, tx, `SELECT budget FROM studio_workflow_budget_accounts WHERE project=? AND workflow=? AND identity=?`, &prior, project, workflow, budget.Identity)
	if err != nil {
		return err
	}
	var totals workflowBudgetTotals
	if _, err = readWorkflowBudgetJSON(ctx, tx, `SELECT totals FROM studio_workflow_budget_totals WHERE project=? AND workflow=?`, &totals, project, workflow); err != nil {
		return err
	}
	old := workflowBudgetTotals{}
	if found {
		old = workflowBudgetContribution(prior)
	}
	if err := replaceWorkflowBudgetTotals(&totals, old, workflowBudgetContribution(budget)); err != nil {
		return err
	}
	budgetRaw, err := json.Marshal(budget)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_workflow_budget_accounts VALUES(?,?,?,?,?)
 ON CONFLICT(project,workflow,identity) DO UPDATE SET run_id=excluded.run_id,budget=excluded.budget`, project, workflow, budget.Identity, run, budgetRaw); err != nil {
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

func readWorkflowBudgetJSON(ctx context.Context, tx *sql.Tx, query string, out any, args ...any) (bool, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, query, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, out)
}

func workflowBudgetContribution(b ExecutionBudgetObservation) workflowBudgetTotals {
	out := workflowBudgetTotals{Input: b.InputTokens, Output: b.OutputTokens,
		Worker: workflowUsageContribution(b.Worker), Supervisor: workflowUsageContribution(b.Supervisor),
		Reasoning: b.Reasoning.Used, Cost: b.Cost.Used,
		WorkerInput: b.InputTokens, WorkerOutput: b.OutputTokens,
		UnknownUsage: uint64(b.UnknownUsage), UnsettledEffects: uint64(b.UnsettledEffects), Accounts: 1, TokenAccounts: 1}
	if b.Input.Unknown || b.Output.Unknown || b.UnknownUsage != 0 {
		out.TokenAccounts = 0
	}
	if b.Supervisor != nil {
		if b.Supervisor.Input.Unknown != 0 || b.Supervisor.Output.Unknown != 0 || b.Supervisor.Input.Inclusion != "total" || b.Supervisor.Output.Inclusion != "total" || b.Supervisor.Input.Known > out.WorkerInput || b.Supervisor.Output.Known > out.WorkerOutput {
			out.TokenAccounts = 0
		} else {
			out.WorkerInput -= b.Supervisor.Input.Known
			out.WorkerOutput -= b.Supervisor.Output.Known
		}
	}
	if b.ReasoningTokens == nil || b.Reasoning.Unknown {
		out.UnknownReasoning = 1
	}
	if b.CostMicros == nil || b.Cost.Unknown {
		out.UnknownCost = 1
	}
	return out
}

func replaceWorkflowBudgetTotals(total *workflowBudgetTotals, old, next workflowBudgetTotals) error {
	for _, value := range []struct {
		total     *uint64
		old, next uint64
	}{
		{&total.Input, old.Input, next.Input}, {&total.Output, old.Output, next.Output},
		{&total.WorkerInput, old.WorkerInput, next.WorkerInput}, {&total.WorkerOutput, old.WorkerOutput, next.WorkerOutput},
		{&total.Reasoning, old.Reasoning, next.Reasoning}, {&total.Cost, old.Cost, next.Cost},
		{&total.UnknownReasoning, old.UnknownReasoning, next.UnknownReasoning}, {&total.UnknownCost, old.UnknownCost, next.UnknownCost},
		{&total.UnknownUsage, old.UnknownUsage, next.UnknownUsage}, {&total.UnsettledEffects, old.UnsettledEffects, next.UnsettledEffects},
		{&total.Accounts, old.Accounts, next.Accounts}, {&total.TokenAccounts, old.TokenAccounts, next.TokenAccounts},
	} {
		if *value.total < value.old || math.MaxUint64-(*value.total-value.old) < value.next {
			return ErrConflict
		}
		*value.total = *value.total - value.old + value.next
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
			if err := json.Unmarshal(raw, &item.Budget); err != nil {
				return err
			}
			out.Accounts = append(out.Accounts, item)
			out.Next = identity
		}
		return rows.Err()
	})
	return out, err
}
