package flow

import (
	"testing"
)

func TestFixAssignmentConfirmedRouting(t *testing.T) {
	v := ReviewVerdict{Version: 1, Binding: reviewFixtureBinding()}
	v.Verdict = DevelopmentChangesRequested
	v.Findings = []ReviewFinding{{ID: "f", Severity: "P2", Path: "x.go", StartLine: 1, EndLine: 1, Summary: "bug", Detail: "fix bug"}}
	for _, kind := range []string{"local", "structural"} {
		a, err := NewFixAssignment(v, []ConfirmedFinding{{ID: "f", Kind: kind}}, FixLineage{Project: "p", Goal: "g", Task: "t", SourceRun: "review", PreviousRun: "implementer", PreviousNodeRun: "implementation-run", ImplementationDigest: [32]byte{1}}, 2)
		if err != nil {
			t.Fatal(err)
		}
		want := OriginalImplementerResume
		if kind == "structural" {
			want = IsolatedFixer
		}
		if a.Mode != want || a.Round != 2 || a.Review.Binding != v.Binding {
			t.Fatalf("assignment: %+v", a)
		}
	}
	if _, err := NewFixAssignment(v, nil, FixLineage{}, 2); err == nil {
		t.Fatal("unconfirmed finding accepted")
	}
}
