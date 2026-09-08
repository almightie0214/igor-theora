package flow

import (
	"context"
	"errors"
	"testing"
)

func TestIntegrationPublishRequiresSameRoundPrepareDependency(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ExecutionGraph)
	}{
		{"other branch", func(g *ExecutionGraph) { g.Development.Nodes[0].BranchID = "other" }},
		{"other round", func(g *ExecutionGraph) { g.Development.Nodes[0].Round++ }},
		{"terminal only", func(g *ExecutionGraph) {
			for i := range g.Edges {
				e := &g.Edges[i]
				if e.From != NodeID(DevelopmentPrepare) {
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
			tc.mutate(&b.Tasks[0].Graph)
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
	g := &b.Tasks[0].Graph
	// Gate and Review still depend on Prepare through success control edges, even
	// when their context Artifacts come from an ordinary producer.
	for i := range g.Edges {
		e := &g.Edges[i]
		if e.Kind == Consumes && e.From == NodeID(DevelopmentPrepare) {
			e.From = "seed"
		}
	}
	if err := validateIntegrationTopology(*g); err != nil {
		t.Fatal(err)
	}
	// Merely retaining the same branch/round Prepare elsewhere is insufficient.
	for i := range g.Edges {
		e := &g.Edges[i]
		if e.From == NodeID(DevelopmentPrepare) {
			e.Kind, e.Outcome = OrdersAfter, ""
		}
	}
	if !errors.Is(validateIntegrationTopology(*g), ErrDevelopmentExpansion) {
		t.Fatal("order-only dependency accepted")
	}
}
