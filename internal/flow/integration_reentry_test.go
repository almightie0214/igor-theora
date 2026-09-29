package flow

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func TestIntegrationBudgetReentryStartsFreshPreparation(t *testing.T) {
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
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
	if err != nil || next.Request == nil || next.Request.WorkUnit != resumed.Prepare || next.Request.Integration.Round != 1 || next.Request.BudgetReference != c.BudgetReference {
		t.Fatal(next, err)
	}
	assertReentryReviewLineage(t, r, c, resumed.Prepare)
	assertIntegrationReentryBindings(t, r, *first.Request)
}

func assertReentryReviewLineage(t *testing.T, r Root, c ReenterIntegrationCommand, prepare WorkID) {
	t.Helper()
	b := mustQueryBundle(t, r, c.Project, "goal-id")
	review, ok := integrationAttemptStage(lineageTask(b, "task-id").Workflow, prepare, DevelopmentReview)
	if !ok {
		t.Fatal("reentry Review missing")
	}
	var q ExecutionRequest
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		q = ExecutionRequest{Project: c.Project, WorkUnit: review.ID}
		return loadIntegrationReentryLineage(t.Context(), tx, &q)
	})
	if err != nil || q.ContinuationRun != c.SourceRun || q.BudgetReference != c.BudgetReference {
		t.Fatal("Review lost reentry budget lineage", q, err)
	}
}

func assertIntegrationReentryBindings(t *testing.T, r Root, source ExecutionRequest) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), source.Project, source.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := lineageTask(b, source.Task).Workflow
	for _, edge := range g.Requirements {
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
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE project=? AND id=?", source.Project, source.RunID).Scan(&state); err != nil || state != "suspended" {
		t.Fatal(state, err)
	}
}
