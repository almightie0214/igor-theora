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
// A Fix or fresh recovery inherits the validated predecessor account across work units.
func budgetIdentity(a AdmissionSnapshot) string {
	if a.PreservedSource != nil {
		return a.PreservedSource.BudgetIdentity
	}
	if a.Accounting != nil {
		return a.Accounting.BudgetIdentity
	}
	if a.Recovery != nil {
		return a.Recovery.BudgetIdentity
	}
	if a.Fix != nil {
		return a.Fix.BudgetIdentity
	}
	r := a.Origin.WorkExecution
	raw, _ := json.Marshal([]string{r.Project, r.Goal, r.Task, r.WorkUnit})
	return fmt.Sprintf("budget-%x", sha256.Sum256(raw))
}

func budgetLimits(b BudgetSnapshot) []byte {
	b.PreviousRun = ""
	raw, _ := json.Marshal(b)
	return raw
}

// claimRunBudget executes inside the same transaction as the durable loop fence.
// A missing terminal keeps the entire allowance held, including after restart.
func claimRunBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (*BudgetSummary, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		return nil, err
	}
	var a AdmissionSnapshot
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	summary, head, err := loadAdmittedBudgetAccount(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	if err = validateClaimedBudgetHead(ctx, tx, a, head); err != nil {
		return nil, err
	}
	if err = approveBudgetLimits(ctx, tx, a, &summary, head != ""); err != nil {
		return nil, err
	}
	summary.Reason, summary.Resumable = "", false
	// A terminal assessment belongs to the predecessor result. Its ledger and
	// correction history remain available, but cannot authorize this Run's stop.
	summary.TokenAssessment = ""
	summary.StartedAt = time.Now().UTC()
	if err = initializeAdmittedProgress(ctx, tx, a, &summary); err != nil {
		return nil, err
	}
	raw, _ = json.Marshal(summary)
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_budget_accounts VALUES(?,?,?) ON CONFLICT(identity) DO UPDATE SET head=excluded.head,summary=excluded.summary`, budgetIdentity(a), run, raw)
	if err == nil {
		err = persistExecutionBudget(ctx, tx, run, summary)
	}
	return &summary, err
}

// Accounting heads carry cumulative charges, never authority to select current
// work. Initial progress follows only the immutable admission's context source.
// Same-Run loop replay restores its saved result without calling this function.
func initializeAdmittedProgress(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, b *BudgetSummary) error {
	q := a.Origin.WorkExecution
	b.Checkpoint, b.CheckpointRun = ProgressCheckpoint{}, ""
	b.RemainingWork = q.RemainingWork
	if b.RemainingWork == "" {
		b.RemainingWork = "execute admitted WorkExecution"
	}
	runs, err := admittedWorkRuns(ctx, tx, a)
	if err != nil {
		return err
	}
	for source := q.ContextSourceRun; source != ""; {
		m, err := replacementManifest(ctx, tx, q.Project, source)
		if err != nil {
			return err
		}
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			source = m.Admission.Origin.WorkExecution.ContextSourceRun
			continue
		}
		if err != nil {
			return err
		}
		if len(raw) == 0 && sameStartReplacement(*q, m.Admission.Origin.WorkExecution) {
			return initializeRetiredProgress(ctx, tx, m, runs, b)
		}
		var result LoopResult
		if json.Unmarshal(raw, &result) != nil || result.Run != m.ID || result.ManifestDigest != m.Digest {
			return ErrConflict
		}
		initializeResultProgress(result, runs, b)
		return nil
	}
	return nil
}

func initializeResultProgress(result LoopResult, runs map[AgentRunID]bool, b *BudgetSummary) {
	if result.Progress.Step != 0 {
		b.Checkpoint, b.CheckpointRun = result.Progress, result.Run
	} else if result.Budget != nil && runs[result.Budget.CheckpointRun] {
		b.Checkpoint, b.CheckpointRun = result.Budget.Checkpoint, result.Budget.CheckpointRun
	} else if result.Progress != (ProgressCheckpoint{}) {
		b.Checkpoint, b.CheckpointRun = result.Progress, result.Run
	}
}

// Loading authentic predecessor accounting is separate from claiming its new head.
func loadAdmittedBudgetAccount(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot) (BudgetSummary, AgentRunID, error) {
	id := budgetIdentity(a)
	var raw []byte
	var head AgentRunID
	err := tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, id).Scan(&head, &raw)
	summary := BudgetSummary{Identity: id, Limits: a.Budget, RemainingWork: "execute admitted WorkExecution"}
	if err == nil {
		var prior BudgetSummary
		if err = json.Unmarshal(raw, &prior); err != nil {
			return BudgetSummary{}, "", err
		}
		if err = validateBudgetLineage(prior); err != nil {
			return BudgetSummary{}, "", err
		}
		summary = prior
		if err = validatePriorBudgetHead(ctx, tx, a, head); err != nil {
			return BudgetSummary{}, "", err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return BudgetSummary{}, "", err
	} else if err = rejectUnaccountedLoops(ctx, tx, id); err != nil {
		return BudgetSummary{}, "", err
	}
	if head == "" && a.PreservedSource != nil {
		prior, found, err := preservedSourceInitialBudget(ctx, tx, a.PreservedSource)
		if err != nil {
			return BudgetSummary{}, "", err
		}
		if !found || prior.Identity != id {
			return BudgetSummary{}, "", ErrConflict
		}
		summary = prior
	}
	return summary, head, nil
}

func validatePriorBudgetHead(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, head AgentRunID) error {
	terminalErr := priorBudgetTerminal(ctx, tx, head)
	if terminalErr == nil {
		return nil
	}
	if replaced, err := replacedExecutionBudgetHead(ctx, tx, a, head); err != nil || replaced {
		return err
	}
	binding := a.Origin.WorkExecution.FreshRecovery
	if a.Recovery == nil || binding == nil || a.Recovery.PreviousRun != head || a.Recovery.BindingDigest != recoveryBindingDigest(*binding) {
		return terminalErr
	}
	return validateRecoveryAccountHead(ctx, tx, *binding, *a.Recovery)
}

// A sealed recovery binds even an absent head. Optional predecessor hints must
// agree too, but cannot replace that negative-account proof.
func validateBudgetHead(a AdmissionSnapshot, head AgentRunID) error {
	if a.Budget.PreviousRun != "" && a.Budget.PreviousRun != head {
		return ErrConflict
	}
	if a.Recovery != nil && a.Recovery.PreviousRun != head {
		return ErrConflict
	}
	return nil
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
	if r.Budget.cappedMeterUnknown() {
		return ErrConflict
	}
	if len(r.Budget.Unsettled) != 0 || len(r.Budget.UnsettledEffects) != 0 {
		return ErrConflict
	}
	return nil
}

// Only a new trusted Flow BudgetReference can change cumulative ceilings.
// Reusing a reference in another scope or with different limits is rejected.
// Even a new approval never erases consumption or unresolved effects.
func approveBudgetLimits(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, s *BudgetSummary, exists bool) error {
	r := a.Origin.WorkExecution
	limits := budgetLimits(a.Budget)
	changed := string(limits) != string(budgetLimits(s.Limits))
	if a.Recovery != nil {
		if exists && changed {
			return ErrConflict
		}
		return nil // Recovery preserves approved ceilings and never mints approval.
	}
	if r.BudgetReference == "" || r.BudgetReference == s.ApprovalReference {
		if exists && changed {
			if supervisorRouteContinuation(ctx, tx, a, s.Limits) {
				s.Limits = a.Budget
				return nil
			}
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
	if err := rebasePreservedSourceBudget(ctx, tx, b); err != nil {
		return err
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
	if err != nil {
		return err
	}
	return persistExecutionBudget(ctx, tx, run, *b)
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

func validateBudgetLineage(b BudgetSummary) error {
	if b.Steps != uint64(len(b.InvocationMeters)) {
		return ErrConflict
	}
	for _, receipt := range b.InvocationMeters {
		if !validInvocationScope(receipt.Scope) {
			return ErrConflict
		}
	}
	projected := BudgetSummary{InvocationMeters: b.InvocationMeters}
	for _, settled := range b.InvocationSettlements {
		if err := projected.settleInvocationMeter(settled); err != nil {
			return err
		}
	}
	if len(projected.InvocationSettlements) != len(b.InvocationSettlements) {
		return ErrConflict
	}
	if b.Checkpoint.ContextView != "" && b.CheckpointRun == "" {
		return ErrConflict
	}
	return nil
}
