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
// decision. SourceRuns covers every Run of the source Node, including attempts
// which never acquired a Studio manifest. It never carries an account identity.
type WorkRecoveryBinding struct {
	Project, Goal, Task   string
	SourceNode, SourceRun string
	DecisionID            string
	SourceRuns            []string
}

type WorkRecoveryEvidence struct {
	Continuation       *RunManifest    `json:",omitempty"`
	Budget             *BudgetSnapshot `json:",omitempty"`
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
	for _, value := range []string{b.Project, b.Goal, b.Task, b.SourceNode, b.SourceRun} {
		if !validKey(value) {
			return ErrConflict
		}
	}
	if !slices.IsSorted(b.SourceRuns) || !slices.Contains(b.SourceRuns, b.SourceRun) {
		return ErrConflict
	}
	for i, run := range b.SourceRuns {
		if !validKey(run) || (i > 0 && run == b.SourceRuns[i-1]) {
			return ErrConflict
		}
	}
	return nil
}

func recoveryBindingDigest(b WorkRecoveryBinding) [32]byte {
	raw, _ := json.Marshal(b)
	return sha256.Sum256(raw)
}

func validateFreshRecoveryRequest(q *NodeRunRequest) error {
	if q == nil || q.FreshRecovery == nil {
		return ErrConflict
	}
	b := *q.FreshRecovery
	if validateWorkRecoveryBinding(b) != nil || !validKey(b.DecisionID) {
		return ErrConflict
	}
	if b.Project != q.Project || b.Goal != q.Goal || b.Task != q.Task || b.SourceNode == q.Node || slices.Contains(b.SourceRuns, q.RunID) {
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
	m, err := s.NodeRunManifest(ctx, b.Project, b.SourceRun)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return WorkRecoveryEvidence{}, err
	}
	result, err := s.workSessionResult(ctx, m)
	if err != nil {
		return WorkRecoveryEvidence{}, err
	}
	if result.Run == "" {
		return out, nil
	}
	if _, err = s.WorkSessionWorkspace(ctx, m); err == nil {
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
	if err := validateFreshRecoveryRequest(c.Origin.NodeRun); err != nil {
		return RunManifest{}, err
	}
	q := c.Origin.NodeRun
	if q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 || len(q.Checkpoint) != 0 {
		return RunManifest{}, ErrConflict
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		q := c.Origin.NodeRun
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
	c.current = func(ctx context.Context, tx *sql.Tx) error {
		seal, limits, err := readWorkRecoveryAccount(ctx, tx, *c.Origin.NodeRun.FreshRecovery)
		if err != nil {
			return err
		}
		if seal != *c.recovery || (limits != nil && string(budgetLimits(*limits)) != string(budgetLimits(c.Budget))) {
			return ErrConflict
		}
		return nil
	}
	return s.Admit(ctx, c)
}

func requireRecoveryAdmission(c AdmissionCommand) error {
	q := c.Origin.NodeRun
	if q == nil || q.FreshRecovery == nil {
		return nil
	}
	if validateFreshRecoveryRequest(q) != nil || c.recovery == nil || c.recovery.BindingDigest != recoveryBindingDigest(*q.FreshRecovery) {
		return ErrConflict
	}
	return nil
}
