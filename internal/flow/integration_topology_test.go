package flow

import (
	"context"
	"errors"
	"testing"
)

func TestIntegrationPublishRequiresSameRoundPrepareDependency(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*WorkflowSpecification)
	}{
		{"other branch", func(g *WorkflowSpecification) { g.Development.Units[0].BranchID = "other" }},
		{"other round", func(g *WorkflowSpecification) { g.Development.Units[0].Round++ }},
		{"terminal only", func(g *WorkflowSpecification) {
			for i := range g.Requirements {
				e := &g.Requirements[i]
				if e.From != WorkID(DevelopmentPrepare) {
					continue
				}
				if e.Kind == Consumes {
					e.From = "seed"
				} else {
					e.Kind, e.Outcome = RequiresTerminal, ""
				}
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := integrationBundle("p", "repo/main", 0)
			tc.mutate(&b.Tasks[0].Workflow)
			r := integrationRoot(t)
			_, err := r.Publish(context.Background(), PublishCommand{Project: b.Project, CommandID: "invalid", Bundle: b})
			if !errors.Is(err, ErrDevelopmentExpansion) {
				t.Fatalf("invalid reservation topology accepted: %v", err)
			}
		})
	}
}

func TestIntegrationPrepareAncestorIncludesTransitiveSuccessEdges(t *testing.T) {
	b := integrationBundle("p", "repo/main", 0)
	g := &b.Tasks[0].Workflow
	// Gate and Review still depend on Prepare through success control edges, even
	// when their context Artifacts come from an ordinary producer.
	for i := range g.Requirements {
		e := &g.Requirements[i]
		if e.Kind == Consumes && e.From == WorkID(DevelopmentPrepare) {
			e.From = "seed"
		}
	}
	if err := validateIntegrationTopology(*g); err != nil {
		t.Fatal(err)
	}
	// Merely retaining the same branch/round Prepare elsewhere is insufficient.
	for i := range g.Requirements {
		e := &g.Requirements[i]
		if e.From == WorkID(DevelopmentPrepare) {
			e.Kind, e.Outcome = OrdersAfter, ""
		}
	}
	if !errors.Is(validateIntegrationTopology(*g), ErrDevelopmentExpansion) {
		t.Fatal("order-only dependency accepted")
	}
}

func appendSameRoundIntegrationAttempt(g *WorkflowSpecification, prefix string, round uint32) map[DevelopmentStage]DevelopmentWorkBinding {
	out := make(map[DevelopmentStage]DevelopmentWorkBinding)
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish} {
		binding := DevelopmentWorkBinding{ID: WorkID(prefix + "-" + string(stage)), Stage: stage, Round: round, BranchID: "main"}
		out[stage] = binding
		g.Development.Units = append(g.Development.Units, binding)
	}
	for _, edge := range []WorkDependency{
		{From: out[DevelopmentPrepare].ID, To: out[DevelopmentGate].ID, Kind: OnOutcome, Outcome: string(DevelopmentClean)},
		{From: out[DevelopmentGate].ID, To: out[DevelopmentReview].ID, Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)},
		{From: out[DevelopmentReview].ID, To: out[DevelopmentPublish].ID, Kind: OnOutcome, Outcome: string(DevelopmentReviewPassed)},
		{From: out[DevelopmentPrepare].ID, To: out[DevelopmentGate].ID, Kind: Consumes, Input: "preparation", Output: "preparation"},
		{From: WorkID(prefix + "-specification"), To: out[DevelopmentReview].ID, Kind: Consumes, Input: "specification", Output: "specification"},
		{From: WorkID(prefix + "-implementation"), To: out[DevelopmentReview].ID, Kind: Consumes, Input: "implementation", Output: "implementation"},
		{From: out[DevelopmentPrepare].ID, To: out[DevelopmentReview].ID, Kind: Consumes, Input: "preparation", Output: "preparation"},
		{From: out[DevelopmentGate].ID, To: out[DevelopmentReview].ID, Kind: Consumes, Input: "gate", Output: "gate"},
		{From: out[DevelopmentPrepare].ID, To: out[DevelopmentPublish].ID, Kind: Consumes, Input: "preparation", Output: "preparation"},
		{From: out[DevelopmentGate].ID, To: out[DevelopmentPublish].ID, Kind: Consumes, Input: "gate", Output: "gate"},
		{From: out[DevelopmentReview].ID, To: out[DevelopmentPublish].ID, Kind: Consumes, Input: "review", Output: "review"},
	} {
		g.Requirements = append(g.Requirements, edge)
	}
	return out
}
