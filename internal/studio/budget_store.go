package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const budgetSchemaSQL = `
CREATE TABLE IF NOT EXISTS studio_budget_accounts(identity TEXT PRIMARY KEY, head TEXT NOT NULL, summary BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS studio_budget_approvals(project TEXT NOT NULL, reference TEXT NOT NULL, identity TEXT NOT NULL, limits BLOB NOT NULL, PRIMARY KEY(project,reference));
`

// Scope is derived from the authenticated immutable Flow origin, never from
// the optional PreviousRun hint, Lane, account, attempt or executor identity.
func budgetIdentity(a AdmissionSnapshot) string {
	r := a.Origin.NodeRun
	raw, _ := json.Marshal([]string{r.Project, r.Goal, r.Task, r.Node})
	return fmt.Sprintf("budget-%x", sha256.Sum256(raw))
}

func budgetLimits(b BudgetSnapshot) []byte {
	b.PreviousRun = ""
	raw, _ := json.Marshal(b)
	return raw
}

// claimBudget executes inside the same transaction as the durable loop fence.
// A missing terminal keeps the entire allowance held, including after restart.
func claimBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (*BudgetSummary, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		return nil, err
	}
	var a AdmissionSnapshot
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	id := budgetIdentity(a)
	var head AgentRunID
	err := tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, id).Scan(&head, &raw)
	summary := BudgetSummary{Identity: id, Limits: a.Budget, RemainingWork: "execute admitted NodeRun"}
	if err == nil {
		var prior BudgetSummary
		if err = json.Unmarshal(raw, &prior); err != nil {
			return nil, err
		}
		summary = prior
		preserveLegacyMeterUnknown(&summary, head)
		if err = priorBudgetTerminal(ctx, tx, head); err != nil {
			return nil, err
		}
		if err = restoreLegacyCheckpoint(ctx, tx, &summary, head); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	} else if err = rejectUnaccountedLoops(ctx, tx, id); err != nil {
		return nil, err
	}
	if a.Budget.PreviousRun != "" && a.Budget.PreviousRun != head {
		return nil, ErrConflict
	}
	if err = approveBudgetLimits(ctx, tx, a, &summary, head != ""); err != nil {
		return nil, err
	}
	summary.Reason, summary.Resumable = "", false
	summary.StartedAt = time.Now().UTC()
	if summary.RemainingWork == "" {
		summary.RemainingWork = "execute admitted NodeRun"
	}
	if a.Origin.NodeRun.RemainingWork != "" {
		summary.RemainingWork = a.Origin.NodeRun.RemainingWork
	}
	raw, _ = json.Marshal(summary)
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_budget_accounts VALUES(?,?,?) ON CONFLICT(identity) DO UPDATE SET head=excluded.head,summary=excluded.summary`, id, run, raw)
	return &summary, err
}

func priorBudgetTerminal(ctx context.Context, tx *sql.Tx, head AgentRunID) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, head).Scan(&raw); err != nil {
		return err
	}
	var r LoopResult
	if len(raw) == 0 || json.Unmarshal(raw, &r) != nil || r.Budget == nil {
		return ErrConflict
	}
	if (&loopBudget{summary: *r.Budget}).cappedMeterUnknown() {
		return ErrConflict
	}
	if len(r.Budget.SettlementUnsettled) != 0 {
		return ErrConflict
	}
	if len(r.Budget.Unsettled) != 0 || len(r.Budget.UnsettledEffects) != 0 || r.Outcome == string(EffectUnknown) || r.Outcome == "interrupted" {
		return ErrConflict
	}
	return nil
}

// Only a new trusted Flow BudgetReference can change cumulative ceilings.
// Reusing a reference in another scope or with different limits is rejected.
// Even a new approval never erases consumption or unresolved effects.
func approveBudgetLimits(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, s *BudgetSummary, exists bool) error {
	r := a.Origin.NodeRun
	limits := budgetLimits(a.Budget)
	changed := string(limits) != string(budgetLimits(s.Limits))
	if r.BudgetReference == "" || r.BudgetReference == s.ApprovalReference {
		if exists && changed {
			return ErrConflict
		}
		return nil
	}
	var identity string
	var old []byte
	err := tx.QueryRowContext(ctx, `SELECT identity,limits FROM studio_budget_approvals WHERE project=? AND reference=?`, r.Project, r.BudgetReference).Scan(&identity, &old)
	if err == nil {
		return ErrConflict // an old approval cannot supersede a newer one
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_budget_approvals VALUES(?,?,?,?)`, r.Project, r.BudgetReference, s.Identity, limits); err != nil {
		return err
	}
	s.ApprovalReference, s.Limits = r.BudgetReference, a.Budget
	return nil
}

func saveBudget(ctx context.Context, tx *sql.Tx, run AgentRunID, b *BudgetSummary) error {
	if b == nil {
		return nil
	}
	raw, _ := json.Marshal(b)
	result, err := tx.ExecContext(ctx, `UPDATE studio_budget_accounts SET summary=? WHERE identity=? AND head=?`, raw, b.Identity, run)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}

func (s *Store) recordBudget(ctx context.Context, run AgentRunID, b BudgetSummary) error {
	return s.transaction(ctx, func(tx *sql.Tx) error { return saveBudget(ctx, tx, run, &b) })
}

// Existing pre-budget loops cannot be interpreted as zero-cost history.
func rejectUnaccountedLoops(ctx context.Context, tx *sql.Tx, identity string) error {
	rows, err := tx.QueryContext(ctx, `SELECT admission FROM studio_runs JOIN studio_loops USING(run_id)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return err
		}
		var a AdmissionSnapshot
		if err = json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if budgetIdentity(a) == identity {
			return ErrConflict
		}
	}
	return rows.Err()
}

// Pre-meter summaries used null without dimension-specific uncertainty lists.
// A later known response must never promote that unknown history to known zero.
func preserveLegacyMeterUnknown(s *BudgetSummary, head AgentRunID) {
	if s.Steps == 0 {
		return
	}
	reference := "legacy-meter/" + string(head)
	if s.CostMicros == nil && len(s.CostUnsettled) == 0 {
		s.CostUnsettled = []string{reference}
	}
	if s.ReasoningTokens == nil && len(s.ReasoningUnsettled) == 0 {
		s.ReasoningUnsettled = []string{reference}
	}
}

// Base-version summaries stored the head Run's checkpoint without its Run ID.
// Bind it only after checking the actual journal, never to the new successor.
func restoreLegacyCheckpoint(ctx context.Context, tx *sql.Tx, s *BudgetSummary, head AgentRunID) error {
	if s.CheckpointRun != "" || s.Checkpoint.ContextView == "" {
		return nil
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? AND step=?`, head, s.Checkpoint.Step).Scan(&raw); err != nil {
		return err
	}
	var checkpoint ProgressCheckpoint
	if json.Unmarshal(raw, &checkpoint) != nil || checkpoint != s.Checkpoint {
		return ErrConflict
	}
	s.CheckpointRun = head
	return nil
}
