package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func checkReopenTalkScope(t *testing.T) { synctest.Test(t, bubblecheckReopenTalkScope) }

func bubblecheckReopenTalkScope(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a, _ := turnFailure(t, f, "response", "a", "")
	implement := runsAt(f.runs("t1"), "implement")[0]
	appendRestartEvent(t, f, implement.ID, agent.ModelResponse, codex.Response{Provider: "codex", Model: "a", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "old dialogue only"}}}, f.clock.Now())
	designOK(t, f.e.openStage(f.ctx, a, "merge"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.MergeRaced, `{}`, f.clock.Now()))
	f.transition("t1", graph.Event{Kind: graph.UserStopped})
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "reconsider"})
	designOK(t, f.db.Reopen(f.ctx, ref(f.task("t1")), "human"))
	turnOpenAgain(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	f.setGate(gateArgs("pass"))
	seen := make(chan codex.Request, 1)
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("fresh.txt", "fresh after close\n"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	next := f.e.newAttempt(f.task("t1"), nil)
	out := f.e.runAttempt(f.ctx, next, true)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatal(out, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, seen)
	if strings.Contains(requestText(req), "old dialogue only") || strings.Contains(requestText(req), "# Attempt 1") || !strings.Contains(req.CacheKey, "a1/") {
		t.Fatal("closed conversation was reused", requestText(req))
	}
	if strings.Contains(requestText(req), "Inherited worktree:") || f.fileAt(next.candidate, "fresh.txt") != "fresh after close\n" {
		t.Fatal("fresh conversation discarded the new tree", requestText(req))
	}
	runs, err := f.db.Runs(f.ctx, ref(f.task("t1")), nil)
	designOK(t, err)
	if prior := runByID(runs, source); prior == nil || prior.Failure != graph.MergeRaced {
		t.Fatal("reopen erased historical failure", runs)
	}
}

func checkReopenModelPlan(t *testing.T) { synctest.Test(t, bubblecheckReopenModelPlan) }

func bubblecheckReopenModelPlan(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a, source := turnFailure(t, f, "response", "a", "")
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	plan, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
	designOK(t, err)
	designOK(t, recordFixtureModelTurn(t, f, a, plan))
	f.transition("t1", graph.Event{Kind: graph.UserStopped})
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "new execution"})
	designOK(t, f.db.Reopen(f.ctx, ref(f.task("t1")), "human"))
	turnOpenAgain(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	// A later historical attempt must not adopt the previous execution's plan.
	executionSQL(t, f, `UPDATE tasks SET status='ready',attempt=2,blocked_reason=NULL WHERE goal_id='g1' AND id='t1'`)
	f.setGate(gateArgs("pass"))
	seen := make(chan codex.Request, 1)
	nextRequest := func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("fresh.txt", "new plan scope\n"), nil
	}
	f.provider.set("t1/a", nextRequest)
	f.provider.set("t1/b", nextRequest)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("t1"), nil)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatal(out, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, seen)
	if req.Model != "a" {
		t.Fatal("new execution reused old a2 model plan", req.Model)
	}
	stored, err := f.db.ModelTurn(f.ctx, ref(f.task("t1")), 2)
	if err != nil || stored == nil || stored.SourceRun != source {
		t.Fatal("historical model plan was erased", stored, err)
	}
}
