package studio

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestConflictWorkSessionPlanning(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) {
			s, c, old := conflictFixFixture(t, mode)
			c.Request.RunID = "" // Flow planning provides no execution capability.
			m, err := s.WorkSession(context.Background(), c.Request)
			if err != nil || m.ID != old.ID {
				t.Fatal("explicit Session source did not retain work across fixer identity", m, err)
			}
			withoutSource := c.Request
			withoutSource.ContextSourceRun = ""
			withoutSource.WorkspaceSourceRun, withoutSource.AccountingSourceRun = withoutSource.ContextSourceRun, withoutSource.ContextSourceRun
			if _, err = s.WorkSession(t.Context(), withoutSource); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("artifact lineage inferred unselected conversation authority", err)
			}
			a, err := fixAssignment(c.Request)
			if err != nil || a.Conflict == nil || len(a.Review) != 0 || a.Verification != "" {
				t.Fatal("generic conflict assignment was interpreted as Review authority", a, err)
			}
		})
	}
}

func TestConflictWorkSessionContinuesOwnRepair(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) { testConflictWorkSessionContinuesOwnRepair(t, mode) })
	}
}

func testConflictWorkSessionContinuesOwnRepair(t *testing.T, mode string) {
	t.Helper()
	s, c, old := conflictFixFixture(t, mode)
	first := admitConflictWorkSessionFix(t, s, c)
	assertConflictWorkSessionIsolation(t, first, old, mode)
	saveConflictWorkSessionProgress(t, s, first)
	c.Request.RunID, c.Request.ContinuationRun = "next-fix", c.Request.RunID
	c.Request.ContextSourceRun = c.Request.ContinuationRun
	c.Request.WorkspaceSourceRun, c.Request.AccountingSourceRun = c.Request.ContextSourceRun, c.Request.ContextSourceRun
	c.Request.ReplacedRuns = []string{"never-admitted"}
	assertConflictWorkSessionSelection(t, s, c, first, old)
	resumed := admitConflictWorkSessionFix(t, s, c)
	assertConflictWorkSessionResume(t, resumed, first)
}

func admitConflictWorkSessionFix(t *testing.T, s *Store, c FixCommand) RunManifest {
	t.Helper()
	first, err := s.AdmitFix(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return first
}

func assertConflictWorkSessionIsolation(t *testing.T, first, old RunManifest, mode string) {
	t.Helper()
	sameLane := first.Admission.Lane == old.Admission.Lane
	if sameLane != (mode == "original_implementer_resume") || first.Admission.Review != nil {
		t.Fatal("generic conflict Fix lost Lane or Review isolation", first.Admission)
	}
}

func saveConflictWorkSessionProgress(t *testing.T, s *Store, first RunManifest) {
	t.Helper()
	ctx := context.Background()
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = first.ID, first.Digest, "budget_exhausted"
	result.Progress = ProgressCheckpoint{Step: 1, Report: "private repair progress"}
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
}

func assertConflictWorkSessionSelection(t *testing.T, s *Store, c FixCommand, first, old RunManifest) {
	t.Helper()
	selected, err := s.WorkSession(context.Background(), c.Request)
	if err != nil || selected.ID != first.ID || selected.ID == old.ID {
		t.Fatal("repair continuation selected the original private session", selected.ID, err)
	}
}

func assertConflictWorkSessionResume(t *testing.T, resumed, first RunManifest) {
	t.Helper()
	if resumed.Admission.Lane != first.Admission.Lane || resumed.Admission.Fix == nil ||
		!resumed.Admission.Fix.Resumed || resumed.Admission.Fix.PreviousRun != first.ID {
		t.Fatal("generic conflict park/resume lost private repair lineage", resumed)
	}
	if resumed.Admission.Budget.PreviousRun != first.ID || resumed.Admission.Fix.BudgetIdentity != first.Admission.Fix.BudgetIdentity {
		t.Fatal("generic conflict resume reset cumulative budget lineage", resumed.Admission)
	}
}
