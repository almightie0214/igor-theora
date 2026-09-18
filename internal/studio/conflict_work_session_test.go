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
			if mode == "isolated_fixer" {
				if !errors.Is(err, sql.ErrNoRows) {
					t.Fatal("isolated repair reused private work session", m, err)
				}
			} else if err != nil || m.ID != old.ID {
				t.Fatal("sealed conflict lineage did not plan retained session", m, err)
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
		t.Run(mode, func(t *testing.T) {
			s, c, old := conflictFixFixture(t, mode)
			ctx := context.Background()
			first, err := s.AdmitFix(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			sameLane := first.Admission.Lane == old.Admission.Lane
			if sameLane != (mode == "original_implementer_resume") || first.Admission.Review != nil {
				t.Fatal("generic conflict Fix lost Lane or Review isolation", first.Admission)
			}
			result, _, err := s.beginLoop(ctx, LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
			if err != nil {
				t.Fatal(err)
			}
			result.Run, result.ManifestDigest, result.Outcome = first.ID, first.Digest, "budget_exhausted"
			result.Progress = ProgressCheckpoint{Step: 1, Report: "private repair progress"}
			if err = s.saveLoop(ctx, &result); err != nil {
				t.Fatal(err)
			}
			c.Request.RunID, c.Request.ContinuationRun = "next-fix", c.Request.RunID
			c.Request.ReplacedRuns = []string{"never-admitted"}
			selected, err := s.WorkSession(ctx, c.Request)
			if err != nil || selected.ID != first.ID || selected.ID == old.ID {
				t.Fatal("repair continuation selected the original private session", selected.ID, err)
			}
			resumed, err := s.AdmitFix(ctx, c)
			if err != nil || resumed.Admission.Lane != first.Admission.Lane || resumed.Admission.Fix == nil || !resumed.Admission.Fix.Resumed || resumed.Admission.Fix.PreviousRun != first.ID {
				t.Fatal("generic conflict park/resume lost private repair lineage", resumed, err)
			}
			if resumed.Admission.Budget.PreviousRun != first.ID || resumed.Admission.Fix.BudgetIdentity != first.Admission.Fix.BudgetIdentity {
				t.Fatal("generic conflict resume reset cumulative budget lineage", resumed.Admission)
			}
		})
	}
}
