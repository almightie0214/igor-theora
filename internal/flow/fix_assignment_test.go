package flow

import (
	"encoding/json"
	"testing"
)

func TestFixAssignmentConfirmedRouting(t *testing.T) {
	v := ReviewVerdict{Binding: reviewFixtureBinding()}
	v.Verdict = DevelopmentChangesRequested
	v.Findings = []ReviewFinding{{ID: "f", Severity: "P2", Path: "x.go", StartLine: 1, EndLine: 1, Summary: "bug", Detail: "fix bug"}}
	for range 2 {
		a, err := NewFixAssignment(v, FixLineage{Project: "p", Goal: "g", Task: "t", SourceRun: "review", PreviousRun: "implementer", PreviousExecution: "implementation-run", FinalizationExecution: "finalization-run", ImplementationDigest: [32]byte{1}}, 2)
		if err != nil {
			t.Fatal(err)
		}
		want := OriginalImplementerResume
		if a.Mode != want || a.Round != 2 || a.Review.Binding != v.Binding {
			t.Fatalf("assignment: %+v", a)
		}
	}
	if _, err := NewFixAssignment(v, FixLineage{}, 2); err == nil {
		t.Fatal("unconfirmed finding accepted")
	}
}

func TestGateFixAssignmentIsTypedAndSealed(t *testing.T) {
	report := ReviewGateEvidence{Binding: reviewFixtureBinding(), Outcome: "hard_violation"}
	lineage := FixLineage{Project: "p", Goal: "g", Task: "t", SourceRun: "gate", PreviousRun: "implementer", PreviousExecution: "implementation-run", FinalizationExecution: "finalization-run", ImplementationDigest: [32]byte{1}}
	a, err := NewGateFixAssignment(report, lineage, 2)
	if err != nil || a.Gate == nil || a.Review != nil || a.Conflict != nil {
		t.Fatalf("gate assignment: %+v %v", a, err)
	}
	raw, _ := json.Marshal(a)
	decoded, err := DecodeFixAssignment(raw)
	if err != nil || decoded.Gate == nil || decoded.Lineage.SourceRun != "gate" {
		t.Fatalf("decoded gate assignment: %+v %v", decoded, err)
	}
}
