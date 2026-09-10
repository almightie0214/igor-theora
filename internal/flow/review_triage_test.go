package flow

import (
	"context"
	"testing"
)

func TestReviewTriageCannotBindForeignAssignmentProducer(t *testing.T) {
	b := developmentSettlementBundle()
	b.Tasks[0].Graph.Development.ReviewTriage = &DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *b.Tasks[0].Graph.Nodes[0].Policy}
	r, c := startDevelopmentSettlement(t, b)
	a := developmentApplication(t, r, c)
	if a.Plan.Triage == "" {
		t.Fatal("missing source-owned triage")
	}
	if _, err := r.SettleDevelopment(context.Background(), c, a); err == nil {
		t.Fatal("foreign seed assignment bypassed triage")
	}
	for i := range a.Bindings {
		if a.Bindings[i].Input == "assignment" {
			a.Bindings[i].From = a.Plan.Triage
		}
	}
	if _, err := r.SettleDevelopment(context.Background(), c, a); err != nil {
		t.Fatal(err)
	}
	q, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "triage"})
	if err != nil || q.Request == nil || q.Request.Node != a.Plan.Triage {
		t.Fatal(q, err)
	}
	m, err := r.ReadClaimMaterial(context.Background(), *q.Request)
	if err != nil || m.Node.ReviewTriage == nil || m.Node.ReviewTriage.Round != 2 || m.Inputs["review"].Binding.ProducerRun != c.RunID {
		t.Fatal(m, err)
	}
}
