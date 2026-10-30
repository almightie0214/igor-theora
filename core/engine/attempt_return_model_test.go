package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnCold(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	_, err = f.db.ResetExecution(f.ctx)
	designOK(t, err)
	returnReader(t, f)
	f.tick()
	selected, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	active, err := f.db.AttemptChoicesActive(f.ctx)
	designOK(t, err)
	if selected.Selected || !active || f.provider.requestCount() != 0 || f.task("t1").Attempt != 1 {
		t.Fatal("cold startup selected or rewound policy", selected)
	}
}

func checkAttemptReturnLater(t *testing.T) {
	f := flowFixture(t)
	designOK(t, f.e.Reset(f.ctx))
	f.e.deps.Limits.MaxAttempts = 1
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := response(laneTerminal("submit"))
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	for attempt := 1; attempt <= 2; attempt++ {
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		out := f.e.attempt(f.ctx, f.task("t1"), nil)
		if out.err != nil || !out.choice || f.task("t1").Attempt != attempt+1 {
			t.Fatal(out, f.task("t1"))
		}
		if attempt == 1 {
			activationReader(t, f)
		} else {
			returnReader(t, f)
		}
	}
	cycles, err := f.db.ModelCycles(f.ctx)
	designOK(t, err)
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if len(cycles) != 1 || len(decisions) != 2 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("return policy duplicated or stopped", cycles, decisions)
	}
	for _, run := range runsAt(f.runs("t1"), "capture") {
		events, err := f.db.Events(f.ctx, run.ID)
		designOK(t, err)
		if run.Failure != graph.EmptyCandidate || countAttemptNotes(events, "attempt_applied") != 1 {
			t.Fatal("capture source not applied once", run)
		}
	}
}

func checkAttemptReturnConversation(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Read only the failed source. ", 150))
	f.write(".theora/roles/advisor/tools.md", "End with submit_advice.")
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a, _, _ := turnFailure(t, f, "response", "a", "")
	// The preceding real implementation has a restorable conversation and a dirty tree.
	implement := runsAt(f.runs("t1"), "implement")[0]
	appendRestartEvent(t, f, implement.ID, agent.ModelResponse, codex.Response{Provider: "codex", Model: "a", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "old dialogue only"}}}, f.clock.Now())
	designOK(t, f.e.openStage(f.ctx, a, "merge"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.MergeRaced, `{}`, store.Usage{}, f.clock.Now()))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	// Existing requests are consumed even with production off.
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	prior, err := f.e.attemptReturnEntry(f.ctx, a.task)
	designOK(t, err)
	if prior == nil {
		t.Fatal("stored request ignored")
	}
	out := f.e.runAttempt(f.ctx, prior, false)
	designOK(t, out.err)
	f.e.deps.Gate = scriptGate{}
	f.setGate(gateArgs("pass"))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	seen := make(chan codex.Request, 1)
	f.provider.set("t1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "fresh b"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out = f.e.attempt(f.ctx, f.task("t1"), nil)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatal(out, f.log.String())
	}
	if f.provider.count("t1/b") != 1 {
		t.Fatal("stored model selection was not used", f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, seen)
	if req.Model != "b" || strings.Contains(requestText(req), "old dialogue only") || strings.Contains(requestText(req), "# Attempt 2") || !strings.Contains(req.CacheKey, "a2") {
		t.Fatal("new attempt inherited the old conversation", requestText(req))
	}
}

func checkAttemptReturnProvider(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	returnReader(t, f)
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	designOK(t, f.e.collect(f.ctx))
	if f.e.canStart() || f.provider.count("t1/reviewer") != 1 || f.task("t1").Attempt != 1 {
		t.Fatal("outage became continue or lost backoff")
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	f.clock.advance(time.Minute)
	if !f.e.canStart() {
		t.Fatal("backoff did not expire")
	}
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	designOK(t, f.e.collect(f.ctx))
	if f.task("t1").Attempt != 2 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("unconfirmed judgment not retried")
	}
}
