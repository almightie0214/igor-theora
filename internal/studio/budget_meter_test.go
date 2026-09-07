package studio

import (
	"context"

	"testing"
)

func TestBudgetApprovalCannotReplayAfterNewerApproval(t *testing.T) {
	s, c, _ := loopFixture(t)
	m, _ := s.Manifest(context.Background(), c.Lane, c.Run)
	b := m.Admission.Budget
	for i, ref := range []string{"first", "second", "first"} {
		next := budgetSuccessor(t, s, c, ref+string(rune('a'+i)), ref, b)
		r, fresh, err := s.beginLoop(context.Background(), next)
		if i == 2 {
			if err == nil {
				t.Fatal("old approval reused")
			}
			return
		}
		if err != nil || !fresh {
			t.Fatal(err)
		}
		r.Run = next.Run
		r.Outcome = "budget_exhausted"
		if err = s.saveLoop(context.Background(), &r); err != nil {
			t.Fatal(err)
		}
	}
}
