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
			if _, err := fixAssignment(c.Request); err == nil {
				t.Fatal("conflict proposal accepted as Review assignment")
			}
		})
	}
}

func TestConflictWorkSessionContinuesOwnRepair(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) {
			s, c, old := conflictFixFixture(t, mode)
			ctx := context.Background()
			a, digest, err := conflictFixAssignment(c.Request)
			if err != nil {
				t.Fatal(err)
			}
			// This selector fixture starts after workspace admission; the native
			// Bridge fixture separately exercises the actual worktree/lease path.
			first, err := s.admitAssignedFix(ctx, c, a, digest, "repair")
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
			c.Request.RunID, c.Request.ContinuationRun = "next-fix", c.Request.RunID
			c.Request.ReplacedRuns = []string{"never-admitted"}
			selected, err := s.WorkSession(ctx, c.Request)
			if err != nil || selected.ID != first.ID || selected.ID == old.ID {
				t.Fatal("repair continuation selected the original private session", selected.ID, err)
			}
		})
	}
}
