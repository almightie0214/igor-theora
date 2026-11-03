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
	if plan.BasisModel != "a" || plan.BasisIndex != 0 || plan.SelectedIndex != 1 || plan.Cycle || plan.Reason != "next" {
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
	for round := 1; round <= maxConflictRounds; round++ {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: round, Stage: "capture", StartedAt: f.clock.Now()})
		designOK(t, err)
		data, err := json.Marshal(map[string]any{"continue": mergedNext{Kind: "conflict", Base: f.base, PreviousBase: f.base, PreviousCandidate: f.base}})
		designOK(t, err)
		designOK(t, f.db.FinishRun(f.ctx, id, "failed", graph.MergeConflict, string(data), f.clock.Now()))
	}
	old := f.e.newAttempt(f.task("t1"), nil)
	_, count, err := f.e.attemptRoundCounts(f.ctx, old)
	designOK(t, err)
	if count != maxConflictRounds {
		t.Fatal("old execution did not exhaust conflict rounds", count)
	}
	a := startReopenScope(t, f)
	a.candidate = f.base
	ordinary, count, err := f.e.attemptRoundCounts(f.ctx, a)
	designOK(t, err)
	if ordinary != 1 || count != 0 {
		t.Fatal("fresh execution inherited old round counts", ordinary, count)
	}
	err = f.e.openConflict(f.ctx, a, f.base, []string{"t1.txt"}, nil)
	if failure(err) != graph.MergeConflict || a.conflictTree == nil {
		t.Fatal("old conflict exhaustion denied a fresh conflict round", err, a.conflictTree)
	}
	_, count = roundCounts(f.runs("t1"), a.round)
	if count != maxConflictRounds {
		t.Fatal("old conflict continuation history was removed", count)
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
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				seen <- req
				return causeReply(false), nil
			})
			var submit agent.Submit
			designOK(t, json.Unmarshal([]byte(causeSubmit("fixed").Arguments), &submit))
			message, err := f.e.checkCause(f.ctx, a, submit, f.base)
			designOK(t, err)
			if !strings.HasPrefix(message, "cause check notice: round 1\n") || f.provider.count("t1/reviewer") != 1 {
				t.Fatal("old cause or notice bypassed the fresh cause check", message, f.provider.count("t1/reviewer"))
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
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	designOK(t, err)
	appendRestartEvent(t, f, id, agent.ModelRequest, codex.Request{Provider: "codex", Model: model,
		Items: []codex.Item{{Kind: "message", Role: "user", Text: "old execution main request"}}}, f.clock.Now())
	appendRestartEvent(t, f, id, agent.ModelResponse, codex.Response{Provider: "codex", Model: model, CacheTTL: ttl, Status: "completed",
		Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "old execution main response"}}, Usage: codex.Usage{Input: 100, Known: codex.UsageKnown{Input: true}}}, f.clock.Now())
	designOK(t, f.db.FinishRun(f.ctx, id, "succeeded", "", `{}`, f.clock.Now()))
	return id
}

func startReopenScope(t *testing.T, f *fixture) *attemptState {
	before := f.runs("t1")
	events := make(map[int64][]store.Event)
	for _, run := range before {
		var err error
		events[run.ID], err = f.db.Events(f.ctx, run.ID)
		designOK(t, err)
	}
	f.transition("t1", graph.Event{Kind: graph.UserStopped})
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "reconsider execution"})
	designOK(t, f.db.Reopen(f.ctx, ref(f.task("t1")), "human"))
	turnOpenAgain(t, f)
	if !reflect.DeepEqual(f.runs("t1"), before) {
		t.Fatal("reopen rewrote old run history")
	}
	for id, old := range events {
		after, err := f.db.Events(f.ctx, id)
		designOK(t, err)
		if len(after) < len(old) || (len(old) > 0 && !reflect.DeepEqual(after[:len(old)], old)) {
			t.Fatal("reopen rewrote old events", id, old, after)
		}
	}
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if state.Selected || f.task("t1").Attempt != 0 {
		t.Fatal("reopen started a new execution before explicit start", state, f.task("t1"))
	}
	selectExecution(t, f, "task", "start", "g1/t1")
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	a.base = f.base
	if a.task.Attempt != 1 {
		t.Fatal("explicit start did not start at attempt one", a.task)
	}
	return a
}
