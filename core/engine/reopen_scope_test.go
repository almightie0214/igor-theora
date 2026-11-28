package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func checkReopenModelBasis(t *testing.T) { synctest.Test(t, bubblecheckReopenModelBasis) }

func bubblecheckReopenModelBasis(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	returnSource(t, f)
	old := seedReopenImplement(t, f, "b", "")
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a := startReopenScope(t, f)
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	designOK(t, f.db.FinishRun(f.ctx, a.runID, "failed", graph.NoSubmit, `{}`, f.clock.Now()))
	plan, err := f.e.nextModelTurn(f.ctx, a, a.runID, 0)
	designOK(t, err)
	if plan.BasisProvider != "codex" || plan.BasisModel != "a" {
		t.Fatal("old response replaced the fresh planned model", plan)
	}
	events, err := f.db.Events(f.ctx, old)
	designOK(t, err)
	basis, err := f.e.runCacheBasis(f.ctx, old)
	designOK(t, err)
	if basis == nil || basis.Response.Model != "b" || len(events) == 0 {
		t.Fatal("old response history was removed", basis, events)
	}
}

func checkReopenCacheScope(t *testing.T) { synctest.Test(t, bubblecheckReopenCacheScope) }

func bubblecheckReopenCacheScope(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	returnSource(t, f)
	old := seedReopenImplement(t, f, "implementer", "5m")
	a := startReopenScope(t, f)
	// Exercise the cache lookup before prepare even if a caller supplies a conversation.
	a.conversation = &agent.Conversation{}
	basis, err := f.e.priorCache(f.ctx, a)
	designOK(t, err)
	if basis != nil {
		t.Fatal("old cache became the fresh main request basis", basis)
	}
	basis, err = f.e.runCacheBasis(f.ctx, old)
	designOK(t, err)
	if basis == nil || basis.Response.CacheTTL != "5m" {
		t.Fatal("old TTL response was not retained for history", basis)
	}
}

func checkReopenRoundScope(t *testing.T) { synctest.Test(t, bubblecheckReopenRoundScope) }

func bubblecheckReopenRoundScope(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	returnSource(t, f)
	for round := 1; round <= 2; round++ {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: round, Stage: "capture", StartedAt: f.clock.Now()})
		designOK(t, err)
		data, err := json.Marshal(map[string]any{"continue": mergedNext{Kind: "conflict_unresolved", Base: f.base, PreviousBase: f.base, Markers: []conflictMarker{{File: "t1.txt", Lines: []int{1}}}}})
		designOK(t, err)
		designOK(t, f.db.FinishRun(f.ctx, id, "failed", graph.ConflictUnresolved, string(data), f.clock.Now()))
	}
	old := f.runs("T-1")
	if end := conflictLoop(old[:len(old)-1], old[len(old)-1]); end == nil {
		t.Fatal("old marker history did not loop")
	}
	a := startReopenScope(t, f)
	a.candidate = f.base
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
	err := f.e.openConflict(f.ctx, a, f.base, []string{"t1.txt"}, []conflictMarker{{File: "t1.txt", Lines: []int{1}}})
	if failure(err) != graph.ConflictUnresolved {
		t.Fatal(err)
	}
	end, loopErr := f.e.detectAttemptLoop(f.ctx, a, err)
	designOK(t, loopErr)
	if end != nil {
		t.Fatalf("reopen inherited marker loop: %+v", end)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	if len(f.runs("T-1")) != len(old)+1 {
		t.Fatal("old history removed")
	}

}

func checkReopenSubmitScope(t *testing.T) {
	for _, notice := range []bool{false, true} {
		name := "stored cause"
		if notice {
			name = "stored notice"
		}
		t.Run(name, fixtureBubble(func(t *testing.T) {
			f := newCauseFixture(t)
			returnSource(t, f)
			parent := seedReopenImplement(t, f, "implementer", "")
			child, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask,
				ParentRun: parent, Attempt: 1, Round: 1, Stage: "review", StartedAt: f.clock.Now()})
			designOK(t, err)
			data, err := json.Marshal(agent.Cause{Prior: []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "old execution resolved"}}})
			designOK(t, err)
			designOK(t, f.db.FinishRun(f.ctx, child, "succeeded", "", string(data), f.clock.Now()))
			if notice {
				appendRestartEvent(t, f, parent, agent.ToolResult, codex.Item{Kind: "function_call_output", Name: "submit", CallID: "submit",
					Output: "cause check notice: round 1\nold execution notice"}, f.clock.Now())
			}
			a := startReopenScope(t, f)
			designOK(t, f.e.taskPacket(f.ctx, a))
			designOK(t, f.e.openStage(f.ctx, a, "implement"))
			a.findings = causeFindings()
			a.feedback = agent.BuildRoundMessage(1, "", a.findings)
			seen := make(chan codex.Request, 1)
			f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				seen <- req
				return causeReply(false), nil
			})
			var submit agent.Submit
			designOK(t, json.Unmarshal([]byte(causeSubmit("fixed").Arguments), &submit))
			message, err := f.e.checkCause(f.ctx, a, submit, f.base)
			designOK(t, err)
			if !strings.HasPrefix(message, "cause check notice: round 1\n") || f.provider.count("T-1/reviewer") != 1 {
				t.Fatal("old cause or notice bypassed the fresh cause check", message, f.provider.count("T-1/reviewer"))
			}
			req := awaitSignal(t, f.waitCtx, seen)
			if !strings.Contains(requestText(req), "# Cause check") {
				t.Fatal("new cause request did not reach the provider", requestText(req))
			}
			children, err := f.db.LaneRuns(f.ctx, parent)
			designOK(t, err)
			if len(children) != 1 || children[0].ID != child || children[0].Result != string(data) || len(causeChildren(t, f)) != 2 {
				t.Fatal("old cause history changed or new cause was not stored", children)
			}
		}))
	}
}

func seedReopenImplement(t *testing.T, f *fixture, model, ttl string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	designOK(t, err)
	appendRestartEvent(t, f, id, agent.ModelRequest, codex.Request{Provider: "codex", Model: model,
		Items: []codex.Item{{Kind: "message", Role: "user", Text: "old execution main request"}}}, f.clock.Now())
	appendRestartEvent(t, f, id, agent.ModelResponse, codex.Response{Provider: "codex", Model: model, CacheTTL: ttl, Status: "completed",
		Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "old execution main response"}}, Usage: codex.Usage{Input: 100, Known: codex.UsageKnown{Input: true}}}, f.clock.Now())
	designOK(t, f.db.FinishRun(f.ctx, id, "succeeded", "", `{}`, f.clock.Now()))
	return id
}

func startReopenScope(t *testing.T, f *fixture) *attemptState {
	before := f.runs("T-1")
	events := make(map[int64][]store.Event)
	for _, run := range before {
		var err error
		events[run.ID], err = f.db.Events(f.ctx, run.ID)
		designOK(t, err)
	}
	f.transition("T-1", graph.Event{Kind: graph.UserStopped})
	f.transition("T-1", graph.Event{Kind: graph.Close, Reason: "reconsider execution"})
	designOK(t, f.db.Reopen(f.ctx, ref(f.task("T-1")), "human"))
	turnOpenAgain(t, f)
	if !reflect.DeepEqual(f.runs("T-1"), before) {
		t.Fatal("reopen rewrote old run history")
	}
	for id, old := range events {
		after, err := f.db.Events(f.ctx, id)
		designOK(t, err)
		if len(after) < len(old) || (len(old) > 0 && !reflect.DeepEqual(after[:len(old)], old)) {
			t.Fatal("reopen rewrote old events", id, old, after)
		}
	}
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if state.Selected || f.task("T-1").Attempt != 0 {
		t.Fatal("reopen started a new execution before explicit start", state, f.task("T-1"))
	}
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.base = f.base
	if a.task.Attempt != 1 {
		t.Fatal("explicit start did not start at attempt one", a.task)
	}
	return a
}
