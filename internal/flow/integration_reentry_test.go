package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestIntegrationBudgetReentryStartsFreshPreparation(t *testing.T) {
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
	b.Tasks[0].Graph.Development.Policy.MaxRounds = 1
	integrationReadyBundle(t, r, b)
	first, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "initial-prepare"})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	c := parkAndReleasePrepare(t, r, *first.Request, "prepare-budget")
	occupyIndependentIntegrationSlots(t, r)
	resumed, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := r.ReenterIntegration(context.Background(), c)
	if err != nil || !reflect.DeepEqual(resumed, replay) {
		t.Fatal(replay, err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: first.Request.Goal, CommandID: "fresh"})
	if err != nil || next.Request == nil || next.Request.Node != resumed.Prepare || next.Request.Integration.Round != 1 || next.Request.BudgetReference != c.BudgetReference {
		t.Fatal(next, err)
	}
	assertIntegrationReentryBindings(t, r, *first.Request)
}

func assertIntegrationReentryBindings(t *testing.T, r Root, source ExecutionRequest) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), source.Project, source.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := lineageTask(b, source.Task).Graph
	for _, edge := range g.Edges {
		binding, ok := developmentBinding(g, edge.To)
		if !ok || binding.Round != 1 || edge.Kind != Consumes {
			continue
		}
		if edge.Input == "preparation" || edge.Input == "gate" || edge.Input == "review" {
			producer, _ := developmentBinding(g, edge.From)
			if producer.Round != 1 {
				t.Fatal("stale review reused", edge)
			}
		}
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_runs WHERE project=? AND id=?", source.Project, source.RunID).Scan(&state); err != nil || state != "suspended" {
		t.Fatal(state, err)
	}
}
