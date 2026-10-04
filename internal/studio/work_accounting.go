package studio

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// WorkAccountingAdmission seals the original cumulative account independently
// from the conversation ledger and retained workspace source.
type WorkAccountingAdmission struct {
	SourceExecution string
	BudgetIdentity  string
	PreviousRun     AgentRunID
}

func prepareAdmissionPreservedSource(ctx context.Context, tx *sql.Tx, a *AdmissionSnapshot) error {
	q := a.Origin.WorkExecution
	if q.PreservedSource == nil {
		return nil
	}
	saved, err := replacementManifest(ctx, tx, q.Project, q.RunID)
	if err == nil {
		p := saved.Admission.Origin.WorkExecution.PreservedSource
		if p == nil || *p != *q.PreservedSource || saved.Admission.PreservedSource == nil {
			return ErrConflict
		}
		a.PreservedSource = new(*saved.Admission.PreservedSource)
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	a.PreservedSource, err = preservedSourceAdmission(ctx, tx, q.Project, q.WorkflowRun, q.ContextKey, q.PreservedSource)
	return err
}

func prepareAdmissionAccounting(ctx context.Context, tx *sql.Tx, a *AdmissionSnapshot) error {
	q := a.Origin.WorkExecution
	if q.AccountingSourceRun == "" {
		return nil
	}
	if q.AccountingSourceRun == q.RunID {
		return ErrConflict
	}
	old, err := replacementManifest(ctx, tx, q.Project, q.RunID)
	if err == nil {
		a.Accounting = old.Admission.Accounting
		if a.Accounting == nil || a.Accounting.SourceExecution != q.AccountingSourceRun {
			return ErrConflict
		}
		if a.Budget.PreviousRun != "" && a.Budget.PreviousRun != a.Accounting.PreviousRun {
			return ErrConflict
		}
		a.Budget.PreviousRun = a.Accounting.PreviousRun
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	source, previous, err := readAccountingSource(ctx, tx, *a)
	if err != nil {
		return err
	}

	if a.Budget.PreviousRun != "" && a.Budget.PreviousRun != previous {
		predecessor, err := accountingPredecessor(ctx, tx, *a, budgetIdentity(source.Admission))
		if err != nil {
			return err
		}
		previous = predecessor
	}
	a.Accounting = &WorkAccountingAdmission{SourceExecution: q.AccountingSourceRun, BudgetIdentity: budgetIdentity(source.Admission), PreviousRun: previous}
	a.Budget.PreviousRun = previous
	return nil
}

// Fix and fresh recovery privately seal their exact predecessor chains.
// Account identity may remain anchored to A while a later fix advances its head.
func accountingPredecessor(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, identity string) (AgentRunID, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, a.Budget.PreviousRun).Scan(&raw); err != nil {
		return "", err
	}
	var prior RunManifest
	if err := decodeManifest(a.Budget.PreviousRun, raw, &prior); err != nil {
		return "", err
	}
	p, q := prior.Admission.Origin.WorkExecution, a.Origin.WorkExecution
	if !sameWorkTask(*q, p) || budgetIdentity(prior.Admission) != identity {
		return "", ErrConflict
	}
	if !accountingPredecessorBound(a, prior, identity) {
		// Accounting is prepared before Sessions, so authenticate the immutable
		// fresh preparation here rather than relying on an unset admission field.
		if err := validateAdmissionSessionPreparation(ctx, tx, &a); err != nil {
			return "", err
		}
		h := a.SessionPreparation.Handoff
		if !a.SessionPreparation.Fresh || q.ContextSourceRun != "" || q.WorkspaceSourceRun != p.RunID || h.SourceExecution != p.RunID || h.WorkspaceSourceRun != p.RunID || h.AccountingSourceRun != q.AccountingSourceRun {
			return "", ErrConflict
		}
	}
	if err := validateRecoverySourceEffects(ctx, tx, recoveryAccountSource{ID: prior.ID, Digest: prior.Digest, BudgetIdentity: budgetIdentity(prior.Admission)}, true); err != nil {
		return "", err
	}
	return prior.ID, nil
}

// readAccountingSource reopens native effects and original account provenance.
func readAccountingSource(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot) (RunManifest, AgentRunID, error) {
	source, err := replacementManifest(ctx, tx, a.Origin.WorkExecution.Project, a.Origin.WorkExecution.AccountingSourceRun)
	if err != nil {
		return source, "", err
	}
	p := source.Admission.Origin.WorkExecution
	if !sameWorkTask(*a.Origin.WorkExecution, p) {
		return source, "", ErrConflict
	}
	previous := source.ID
	if sameStartReplacement(*a.Origin.WorkExecution, p) {
		return source, previous, validateRetiredAccountingEffects(ctx, tx, source.ID)
	}
	var loops int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_loops WHERE run_id=?`, source.ID).Scan(&loops); err != nil {
		return source, "", err
	}
	stopped, err := stoppedAccountingContinuation(ctx, tx, a, source)
	if err != nil {
		return source, "", err
	}
	if err := validateRecoverySourceEffects(ctx, tx, recoveryAccountSource{ID: source.ID, Digest: source.Digest, BudgetIdentity: budgetIdentity(source.Admission)}, loops != 0, stopped...); err != nil {
		return source, "", err
	}
	if loops == 0 {
		previous = source.Admission.Budget.PreviousRun
	} else if err := priorBudgetTerminal(ctx, tx, source.ID); err != nil {
		return source, "", err
	}
	return source, previous, nil
}

func accountingPredecessorBound(a AdmissionSnapshot, prior RunManifest, identity string) bool {
	q, p := a.Origin.WorkExecution, prior.Admission.Origin.WorkExecution
	if a.Fix != nil && a.Fix.BudgetIdentity == identity {
		return prior.ID == a.Fix.PreviousRun || p.RunID == q.ContinuationRun || slices.Contains(q.ReplacedRuns, p.RunID)
	}
	if q.SelectedSession == prior.Admission.Session && q.ContextKey == p.ContextKey && q.ContextSourceRun == p.RunID && q.WorkspaceSourceRun == p.RunID {
		return true
	}
	return a.Recovery != nil && a.Recovery.BudgetIdentity == identity && a.Recovery.PreviousRun == prior.ID && q.FreshRecovery != nil && recoverySourceContains(*q.FreshRecovery, p.WorkUnit, p.RunID)
}
