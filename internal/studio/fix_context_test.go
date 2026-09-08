package studio

import (
	"context"
	"testing"
)

func TestIsolatedFixContextDoesNotExposePredecessorBudgetCheckpoint(t *testing.T) {
	s, c, _, terminal := fixFixture(t, "isolated_fixer")
	m, err := s.AdmitFix(context.Background(), c)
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
