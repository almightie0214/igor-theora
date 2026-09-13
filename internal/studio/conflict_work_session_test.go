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
