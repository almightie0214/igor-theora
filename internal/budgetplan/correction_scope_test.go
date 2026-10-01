package budgetplan

import "testing"

func TestCorrectionInheritanceUsesAdmittedHistory(t *testing.T) {
	for _, continuation := range []bool{false, true} {
		r := testRequest(112000, 100000)
		r.Allocation.Correction = "accounting-only correction"
		if continuation {
			r.History = []Assessment{{Correction: "current scoped correction"}, {Plan: "next plan"}}
		}
		g, err := Decide(r, testAssessment(r))
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if continuation {
			want = "current scoped correction"
		}
		if g.Allocation.Correction != want {
			t.Fatalf("continuation=%v: correction=%q want=%q", continuation, g.Allocation.Correction, want)
		}
	}
}
