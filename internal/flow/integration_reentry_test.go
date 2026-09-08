package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestIntegrationBudgetReentryStartsFreshPreparation(t *testing.T) {
	r, result, intent := headChangeRoundsFixture(t, 1)
	plan, err := r.PlanDevelopment(context.Background(), result)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(context.Background(), result, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	b, err := r.QueryBundle(context.Background(), result.Project, intent.Request.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	revision := lineageTask(b, intent.Request.Task).Graph.Revision
	release := SettleIntegrationReservationCommand{Project: result.Project, CommandID: "release", Reservation: intent.Reservation, SourceRun: result.RunID, ExpectedRevision: revision}
	out, err := r.SettleIntegrationReservation(context.Background(), release)
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	occupyIndependentIntegrationSlots(t, r)
	c := ReenterIntegrationCommand{Project: result.Project, CommandID: "reenter", Reservation: intent.Reservation, SourceRun: result.RunID, ExpectedRevision: revision, BudgetReference: "approved-more-rounds", MaxRounds: 2}
	resumed, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := r.ReenterIntegration(context.Background(), c)
	if err != nil || !reflect.DeepEqual(resumed, replay) {
		t.Fatal(replay, err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: intent.Request.Goal, CommandID: "fresh"})
	if err != nil || next.Request == nil || next.Request.Node != resumed.Prepare || next.Request.Integration.Round != 2 {
		t.Fatal(next, err)
	}
	assertIntegrationReentryBindings(t, r, result, intent)
}

func assertIntegrationReentryBindings(t *testing.T, r Root, result SettleCommand, intent IntegrationIntent) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), result.Project, intent.Request.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := lineageTask(b, intent.Request.Task).Graph
	for _, edge := range g.Edges {
		binding, ok := developmentBinding(g, edge.To)
		if !ok || binding.Round != 2 || edge.Kind != Consumes {
			continue
		}
		if edge.Input == "preparation" || edge.Input == "gate" || edge.Input == "review" {
			producer, _ := developmentBinding(g, edge.From)
			if producer.Round != 2 {
				t.Fatal("stale review reused", edge)
			}
		}
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_runs WHERE project=? AND id=?", result.Project, result.RunID).Scan(&state); err != nil || state != "succeeded" {
		t.Fatal(state, err)
	}
}

func assertFixedRepairReenters(t *testing.T, r Root, c ConflictRepairCommand) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), c.Project, c.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	release := conflictReleaseCommand(t, r)
	release.ExpectedRevision = lineageTask(b, c.Task).Graph.Revision
	out, err := r.SettleIntegrationReservation(context.Background(), release)
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "repaired-prepare"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	binding, _ := developmentBinding(lineageTask(b, c.Task).Graph, next.Request.Node)
	if binding.Stage != DevelopmentPrepare || binding.Round != 2 {
		t.Fatal(binding)
	}
}

func TestIntegrationReleasedConflictAnalysisAndRepair(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	release := conflictReleaseCommand(t, r)
	release.ExpectedRevision = c.ExpectedRevision
	out, err := r.SettleIntegrationReservation(context.Background(), release)
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	receipt, err := r.ApplyConflictRepair(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fresh"})
	if err != nil || next.Request == nil || next.Request.Node != receipt.Nodes[0] {
		t.Fatal(next, err)
	}
}
