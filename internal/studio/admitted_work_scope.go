package studio

import (
	"context"
	"database/sql"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// Work evidence follows the immutable admission's selected context lineage.
// Accounting-only predecessors, sibling Sessions and future heads are not work
// instructions. Contextless attempts still contribute their scoped assessments.
func admittedWorkRuns(ctx context.Context, tx *sql.Tx, admission AdmissionSnapshot) (map[AgentRunID]bool, error) {
	runs := make(map[AgentRunID]bool)
	q := admission.Origin.WorkExecution
	for source := q.RunID; source != ""; {
		m, err := replacementManifest(ctx, tx, q.Project, source)
		if err != nil {
			return nil, err
		}
		p := m.Admission.Origin.WorkExecution
		if runs[m.ID] || !sameWorkTask(*q, p) || m.Admission.Session != admission.Session || p.ContextKey != q.ContextKey {
			return nil, ErrConflict
		}
		runs[m.ID] = true
		source = p.ContextSourceRun
	}
	return runs, nil
}

// Only the model projection omits work decisions from another work scope. The
// allocation receipt remains exact for Flow's CAS, reconciliation and replay.
func (s *Store) workTokenAllocation(ctx context.Context, run AgentRunID, allocation budgetplan.Allocation) (budgetplan.Allocation, error) {
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		a, err := sessionAdmissionTx(ctx, tx, run)
		if err != nil {
			return err
		}
		runs, err := admittedWorkRuns(ctx, tx, a)
		if err != nil {
			return err
		}
		if !runs[AgentRunID(allocation.SourceRun)] {
			allocation = budgetplan.Allocation{Position: allocation.Position, Total: allocation.Total, Policy: allocation.Policy}
		}
		return nil
	})
	return allocation, err
}

func (s *Store) appendWorkBudgetCorrection(ctx context.Context, run AgentRunID, input *InvocationRequest, allocation budgetplan.Allocation) error {
	current, err := s.workTokenAllocation(ctx, run, allocation)
	if err != nil {
		return err
	}
	appendBudgetCorrection(input, current)
	return nil
}
