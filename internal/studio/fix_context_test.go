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
	if projected.CheckpointRun != "" || projected.Checkpoint.Report != "" || projected.RemainingWork != "continue the assigned fix work" {
		t.Fatal("private context leaked", projected)
	}
	if terminal.Budget.Checkpoint.Report == "" || projected.InputTokens != terminal.Budget.InputTokens {
		t.Fatal("accounting evidence mutated")
	}
	a, err := fixAssignment(c.Request)
	if err != nil || a.Conflict == nil || len(a.Review) != 0 || m.Admission.Review != nil || m.Admission.Lane == old.Admission.Lane || len(m.Admission.Origin.WorkExecution.Checkpoint) != 0 {
		t.Fatal("isolated conflict Fix exposed predecessor Review/Lane/context", a, m.Admission, err)
	}
}

func admitConflictContextFixture(t *testing.T, s *Store, c FixCommand) (RunManifest, error) {
	t.Helper()
	return s.AdmitFix(context.Background(), c)
}
