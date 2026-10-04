package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
)

// WorkRecoveryBinding is projected only from Flow's authenticated recovery
// decision. Sources is flat accounting ancestry, oldest WorkUnit first, including
// attempts without a Studio manifest. It never carries an account identity.
type WorkRecoveryBinding struct {
	Project, Goal, Task       string
	SourceWorkUnit, SourceRun string
	DecisionID                string
	Sources                   []WorkRecoverySource
}

type WorkRecoverySource struct {
	WorkUnit string
	Runs     []string
}

type WorkRecoveryEvidence struct {
	Stopped            *StoppedWorkEvidence       `json:",omitempty"`
	PreflightStop      *WorkRecoveryPreflightStop `json:",omitempty"`
	Continuation       *RunManifest               `json:",omitempty"`
	Budget             *BudgetSnapshot            `json:",omitempty"`
	FreshEligible      bool
	AccountingObserved bool
	Blocker            string `json:",omitempty"`
}

// WorkRecoveryAdmission is minted privately by Studio after reopening the source
// account. Workspace continuity is deliberately independent of this seal.
type WorkRecoveryAdmission struct {
	BindingDigest  [32]byte
	BudgetIdentity string
	PreviousRun    AgentRunID
}

var errRecoveryBudgetExhausted = errors.New("Studio recovery budget exhausted")

func validateWorkRecoveryBinding(b WorkRecoveryBinding) error {
	for _, value := range []string{b.Project, b.Goal, b.Task, b.SourceRun} {
		if !validKey(value) {
			return ErrConflict
		}
	}
	if len(b.Sources) == 0 || b.Sources[len(b.Sources)-1].WorkUnit != b.SourceWorkUnit {
		return ErrConflict
	}
	seen := map[string]bool{}
	for _, source := range b.Sources {
		if seen[source.WorkUnit] || !validIdentityText(source.WorkUnit) || !validRecoveryRuns(source.Runs) {
			return ErrConflict
		}
		seen[source.WorkUnit] = true
	}
	if !recoverySourceContains(b, b.SourceWorkUnit, b.SourceRun) {
		return ErrConflict
	}
	return nil
}

func validRecoveryRuns(runs []string) bool {
	if len(runs) == 0 || !slices.IsSorted(runs) {
		return false
	}
	for i, run := range runs {
		if !validKey(run) || (i > 0 && run == runs[i-1]) {
			return false
		}
	}
	return true
}

func recoverySourceContains(b WorkRecoveryBinding, node, run string) bool {
	return slices.ContainsFunc(b.Sources, func(source WorkRecoverySource) bool {
		return source.WorkUnit == node && slices.Contains(source.Runs, run)
	})
}

func recoverySourceRuns(b WorkRecoveryBinding) []string {
	var runs []string
	for _, source := range b.Sources {
		runs = append(runs, source.Runs...)
	}
	return runs
}

func recoveryBindingDigest(b WorkRecoveryBinding) [32]byte {
	raw, _ := json.Marshal(b)
	return sha256.Sum256(raw)
}

func validateFreshRecoveryRequest(q *WorkExecutionRequest) error {
	if q == nil || q.FreshRecovery == nil {
		return ErrConflict
	}
	b := *q.FreshRecovery
	if validateWorkRecoveryBinding(b) != nil || !validKey(b.DecisionID) {
		return ErrConflict
	}
	if b.Project != q.Project || b.Goal != q.Goal || b.Task != q.Task || b.SourceWorkUnit == q.WorkUnit || slices.Contains(recoverySourceRuns(b), q.RunID) {
		return ErrConflict
	}
	return nil
}

// QueryWorkRecovery reports Studio facts only. Crew authority and Flow's live
// claims, operations and resource fences must be checked by their owners.
// A storage error is never interpreted as an absent source or zero usage.
func (s *Store) QueryWorkRecovery(ctx context.Context, b WorkRecoveryBinding) (out WorkRecoveryEvidence, err error) {
	if err = validateWorkRecoveryBinding(b); err != nil {
		return out, err
	}
	if stopped, found, stopErr := s.stoppedWorkRecovery(ctx, b); found || stopErr != nil {
		return stopped, stopErr
	}
	return s.queryWorkRecoveryAccount(ctx, b)
}

func (s *Store) queryWorkRecoveryAccount(ctx context.Context, b WorkRecoveryBinding) (out WorkRecoveryEvidence, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		seal, limits, err := readWorkRecoveryAccount(ctx, tx, b)
		out.Budget = limits
		out.AccountingObserved = seal.PreviousRun != ""
		return err
	})
	if errors.Is(err, ErrConflict) {
		out.Blocker = "studio_accounting_unsettled"
		if errors.Is(err, errRecoveryBudgetExhausted) {
			out.Blocker = "studio_budget_exhausted"
		}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.FreshEligible = true
	m, err := s.WorkExecutionManifest(ctx, b.Project, b.SourceRun)
	// Accounting and effects were authenticated independently above. A retained
	// packet that cannot execute under the current contract only rules out
	// continuation; storage failures still prevent recovery.
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, ErrConflict):
		return out, nil
	}
	if err != nil {
		return WorkRecoveryEvidence{}, err
	}
	result, err := s.workSessionResult(ctx, m)
	if err != nil {
		if !errors.Is(err, ErrConflict) {
			return WorkRecoveryEvidence{}, err
		}
		// Accounting eligibility was verified above. An unfinished historical
		// loop cannot be restored as a continuation, but need not hide a fresh
		// execution's eligibility. Flow still owns the current Start and writers.
		return out, nil
	}
	if result.Run == "" {
		return out, nil
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		out.PreflightStop, err = readWorkRecoveryPreflightStop(ctx, tx, m)
		return err
	})
	if err != nil {
		return WorkRecoveryEvidence{}, err
	}
	_, err = s.recoverableWorkSessionWorkspace(ctx, m)
	if err == nil {
		out.Continuation = &m
	} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, ErrConflict) {
		return WorkRecoveryEvidence{}, err
	}
	return out, nil
}

// AdmitFreshWork appends a fresh workspace admission while sealing the original
// cumulative account. Replay uses its original seal even after dispatch moved
// the account head; a new admission rechecks evidence within Admit's transaction.
func (s *Store) AdmitFreshWork(ctx context.Context, c AdmissionCommand) (RunManifest, error) {
	if err := validateFreshRecoveryRequest(c.Origin.WorkExecution); err != nil {
		return RunManifest{}, err
	}
	q := c.Origin.WorkExecution
	if q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 || len(q.Checkpoint) != 0 {
		return RunManifest{}, ErrConflict
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		q := c.Origin.WorkExecution
		old, err := replacementManifest(ctx, tx, q.Project, q.RunID)
		if err == nil {
			c.recovery = old.Admission.Recovery
			if c.recovery == nil {
				return ErrConflict
			}
			c.Budget.PreviousRun = c.recovery.PreviousRun
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		seal, limits, err := readWorkRecoveryAccount(ctx, tx, *q.FreshRecovery)
		if err != nil {
			return err
		}
		if limits != nil && string(budgetLimits(*limits)) != string(budgetLimits(c.Budget)) {
			return ErrConflict
		}
		c.recovery, c.Budget.PreviousRun = &seal, seal.PreviousRun
		return nil
	})
	if err != nil {
		return RunManifest{}, err
	}
	current := c.current
	c.current = func(ctx context.Context, tx *sql.Tx) error {
		seal, limits, err := readWorkRecoveryAccount(ctx, tx, *c.Origin.WorkExecution.FreshRecovery)
		if err != nil {
			return err
		}
		if seal != *c.recovery || (limits != nil && string(budgetLimits(*limits)) != string(budgetLimits(c.Budget))) {
			return ErrConflict
		}
		if current != nil {
			return current(ctx, tx)
		}
		return nil
	}
	return s.Admit(ctx, c)
}

func requireRecoveryAdmission(c AdmissionCommand) error {
	q := c.Origin.WorkExecution
	if q == nil || q.FreshRecovery == nil {
		return nil
	}
	if validateFreshRecoveryRequest(q) != nil || c.recovery == nil || c.recovery.BindingDigest != recoveryBindingDigest(*q.FreshRecovery) {
		return ErrConflict
	}
	if c.fix != nil && c.fix.BudgetIdentity != c.recovery.BudgetIdentity {
		return ErrConflict
	}
	return nil
}
