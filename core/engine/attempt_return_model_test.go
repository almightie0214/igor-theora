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

func checkAttemptReturnCold(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnCold) }

func bubblecheckAttemptReturnCold(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	_, err = f.db.ResetExecution(f.ctx)
	designOK(t, err)
	returnReader(t, f)
	f.tick()
	selected, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	if selected.Selected || f.provider.requestCount() != 0 || f.task("t1").Attempt != 1 {
		t.Fatal("cold startup selected or rewound policy", selected)
	}
}

func checkAttemptReturnLater(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnLater) }

func bubblecheckAttemptReturnLater(t *testing.T) {
	f := flowFixture(t)
	designOK(t, f.e.Reset(f.ctx))

	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := response(laneTerminal("submit"))
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("t1"), nil); out.err != nil || f.task("t1").Attempt != 2 {
		t.Fatal("first failure did not retry", out, f.task("t1"))
	}
	returnReader(t, f)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("t1"), nil)
	if out.err != nil {
		t.Fatal(out.err)
	}
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("t1"); task.Status != graph.Pending || task.Attempt != 2 {
		t.Fatal("exhausted retry did not split", task, f.log.String())
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 || notices[0].Choice != "continue" || notices[0].Fallback || notices[1].Choice != "split" || notices[1].Tasks != 1 {
		t.Fatal("each step recorded one notice", notices)
	}
	if f.provider.count("t1/reviewer") != 1 {
		t.Fatal("the first failure asked for a judgment", f.log.String())
	}
	for _, run := range runsAt(f.runs("t1"), "capture") {
		if run.Failure != graph.EmptyCandidate || countAttemptAdvice(t, f, run.ID, true) != 1 {
			t.Fatal("capture source not applied once", run)
		}
	}
}

func checkAttemptReturnConversation(t *testing.T) {
	synctest.Test(t, bubblecheckAttemptReturnConversation)
}

func bubblecheckAttemptReturnConversation(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Read only the failed source. ", 150))
	f.write(".theora/roles/advisor/tools.md", "End with submit_advice.")
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a := laneAttempt(t, f)
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := writeSubmit("t1.txt", "first\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	designOK(t, f.e.implement(f.ctx, a))
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
	// The preceding real implementation has a restorable conversation and a dirty tree.
	implement := runsAt(f.runs("t1"), "implement")[0]
	appendRestartEvent(t, f, implement.ID, agent.ModelResponse, codex.Response{Provider: "codex", Model: "a", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "old dialogue only"}}}, f.clock.Now())
	designOK(t, f.e.openStage(f.ctx, a, "merge"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.MergeRaced, `{}`, f.clock.Now()))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	prior, err := f.e.resume(f.ctx, a.task)
	designOK(t, err)
	if prior == nil {
		t.Fatal("stored request ignored")
	}
	out := f.e.runAttempt(f.ctx, prior, false)
	designOK(t, out.err)
	f.e.deps.Gate = scriptGate{}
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

// A provider outage while writing the split never stops the Task: it falls back to a retry and keeps backoff.
func checkAttemptReturnProvider(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnProvider) }

func bubblecheckAttemptReturnProvider(t *testing.T) {
	f, a, first := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), first, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a.choiceSource = first
	designOK(t, f.e.returnAttempt(f.ctx, a).err)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	second := openCaptureFailure(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("t1")), second, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	returnReader(t, f)
	designOK(t, f.e.start(f.ctx, ref(f.task("t1"))))
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	designOK(t, f.e.collect(f.ctx))
	task := f.task("t1")
	if task.Status != graph.ReadyStatus || task.Attempt != 3 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("outage stopped the Task or reasked its judgment", task, f.log.String())
	}
	if f.e.canStart() {
		t.Fatal("provider outage lost its backoff")
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 || notices[0].Choice != "continue" || notices[1].Choice != "continue" || !notices[1].Fallback {
		t.Fatal("outage did not fall back to a retry", notices)
	}
	if f.provider.count("t1/implementer") != 0 {
		t.Fatal("outage bypassed the choice")
	}
}
