package studio

import (
	"context"
	"testing"
)

func TestIsolatedFixContextDoesNotExposePredecessorBudgetCheckpoint(t *testing.T) {
	s, c, old := conflictFixFixture(t, "isolated_fixer")
	terminal, err := s.workSessionResult(context.Background(), old)
	if err != nil {
		t.Fatal(err)
	}
	m, err := admitConflictContextFixture(t, s, c)
	if err != nil {
		t.Fatal(err)
	}
	projected := fixContextBudget(m, *terminal.Budget)
	if projected.CheckpointRun != "" || projected.Checkpoint.Report != "" || projected.RemainingWork != "address confirmed review findings" {
		t.Fatal("private context leaked", projected)
	}
	if terminal.Budget.Checkpoint.Report == "" || projected.InputTokens != terminal.Budget.InputTokens {
		t.Fatal("accounting evidence mutated")
	}
}

// Unit context fixture uses the current sealed conflict assignment and shared
// admission mechanism; it does not claim Git workspace or full pipeline validation.
func admitConflictContextFixture(t *testing.T, s *Store, c FixCommand) (RunManifest, error) {
	t.Helper()
	a, digest, err := conflictFixAssignment(c.Request)
	if err != nil {
		return RunManifest{}, err
	}
	return s.admitAssignedFix(context.Background(), c, a, digest, "resolve integration conflict")
}
