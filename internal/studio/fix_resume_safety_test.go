package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func assertFixResumeRejected(t *testing.T, s *Store, c FixCommand) {
	t.Helper()
	c.Request.RunID = "forged-resume"
	c.Request.ContinuationRun = "unrelated-run"
	if _, err := s.AdmitFix(context.Background(), c); err == nil {
		t.Fatal("unrelated continuation admitted")
	}
}

func TestIsolatedFixZeroStepResumeDoesNotImportAccountingContext(t *testing.T) {
	s, c, _ := conflictFixFixture(t, "isolated_fixer")
	ctx := context.Background()
	first, err := admitConflictContextFixture(t, s, c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = first.ID, first.Digest, "budget_exhausted"
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
	c.Request.ContinuationRun = c.Request.RunID
	c.Request.RunID = "zero-step-resume"
	c.Request.Checkpoint, _ = json.Marshal(result.Budget.Checkpoint)
	c.Request.BudgetReference = "resume-approval"
	resumed, err := admitConflictContextFixture(t, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.Admission.Origin.WorkExecution.Checkpoint) != 0 {
		t.Fatal("private accounting checkpoint imported")
	}
	if fixContextBudget(resumed, *result.Budget).Checkpoint.Report != "" {
		t.Fatal("private budget guidance imported")
	}
}
