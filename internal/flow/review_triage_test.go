package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestReviewTriageCannotBindForeignAssignmentProducer(t *testing.T) {
	b := developmentSettlementBundle()
	b.Tasks[0].Graph.Development.ReviewTriage = &DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *b.Tasks[0].Graph.Nodes[0].Policy}
	r, c := startDevelopmentSettlement(t, b)
	a := developmentApplication(t, r, c)
	if a.Plan.Triage == "" || len(a.Plan.AddNodes) != 0 || len(a.Bindings) != 0 {
		t.Fatal("source result was not triage-only", a)
	}
	receipt, err := r.SettleDevelopment(context.Background(), c, a)
	if err != nil || receipt.Expansion == nil || receipt.Expansion.Triage != a.Plan.Triage || len(receipt.Expansion.AddNodes) != 0 {
		t.Fatal("source triage settlement", receipt, err)
	}
	assignment := claimCorrectionAssignment(t, r, b.Project, "triage", "triage-result", "triage-result")
	accepted, err := r.SettleDevelopmentResult(t.Context(), assignment, "foreign-assignment")
	if err != nil || accepted.Expansion == nil || len(accepted.Expansion.AddNodes) == 0 {
		t.Fatal("triage assignment settlement", accepted, err)
	}
	current := mustQueryBundle(t, r, b.Project, b.ID)
	assertExactTriageAssignment(t, current.Tasks[0].Graph, accepted.Expansion.AddNodes[0].ID, a.Plan.Triage)
}

func TestReviewTriageRejectsSuppliedForeignAssignmentBinding(t *testing.T) {
	r, source := startDevelopmentSettlement(t, developmentSettlementBundle())
	_, assignment := prepareCorrectionAssignment(t, r, source)
	application := developmentApplication(t, r, assignment)
	for i := range application.Bindings {
		if application.Bindings[i].Input == "assignment" {
			application.Bindings[i].From = "seed"
		}
	}
	before := developmentCounts(t, r)
	if _, err := r.SettleDevelopment(t.Context(), assignment, application); err == nil {
		t.Fatal("foreign assignment binding accepted")
	}
	if after := developmentCounts(t, r); !reflect.DeepEqual(before, after) {
		t.Fatalf("foreign binding partially settled: %v -> %v", before, after)
	}
}

func assertExactTriageAssignment(t *testing.T, graph ExecutionGraph, fix, triage NodeID) {
	t.Helper()
	for _, edge := range graph.Edges {
		if edge.To == fix && edge.Kind == Consumes && edge.Input == "assignment" {
			if edge.From != triage {
				t.Fatal("foreign assignment producer was accepted", edge)
			}
			return
		}
	}
	t.Fatal("accepted Fix has no assignment producer")
}

func TestReviewCorrectionAdvancesRoundOnlyWhenAssignmentSettles(t *testing.T) {
	b := developmentSettlementBundle()
	b.Tasks[0].Graph.Development.ReviewTriage = &DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *b.Tasks[0].Graph.Nodes[0].Policy}
	r, review := startDevelopmentSettlement(t, b)
	receipt, err := r.SettleDevelopmentResult(t.Context(), review, "foreign-assignment")
	if err != nil || receipt.Expansion == nil || receipt.Expansion.Triage == "" || len(receipt.Expansion.AddNodes) != 0 {
		t.Fatalf("review installed correction before assignment: %+v %v", receipt, err)
	}
	current := mustQueryBundle(t, r, review.Project, "goal-id")
	for _, binding := range current.Tasks[0].Graph.Development.Nodes {
		if binding.Round == 2 {
			t.Fatalf("round advanced before assignment settlement: %+v", binding)
		}
	}
	result := claimCorrectionAssignment(t, r, review.Project, "triage", "triage-result", "triage-result")
	accepted, err := r.SettleDevelopmentResult(t.Context(), result, receipt.Expansion.Triage)
	if err != nil || accepted.Expansion == nil || len(accepted.Expansion.AddNodes) != 6 || accepted.Expansion.AddNodes[0].Stage != DevelopmentFix || accepted.Expansion.AddNodes[0].Round != 2 {
		t.Fatalf("assignment did not install exact correction chain: %+v %v", accepted, err)
	}
	replay, err := r.SettleDevelopmentResult(t.Context(), result, "changed")
	if err != nil || replay.Expansion == nil || replay.Expansion.Identity != accepted.Expansion.Identity {
		t.Fatalf("assignment replay changed correction: %+v %v", replay, err)
	}
}
