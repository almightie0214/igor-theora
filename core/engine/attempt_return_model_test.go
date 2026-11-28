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
	if selected.Selected || f.provider.requestCount() != 0 || f.task("T-1").Attempt != 1 {
		t.Fatal("cold startup selected or rewound policy", selected)
	}
}

func checkAttemptReturnLater(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnLater) }

func bubblecheckAttemptReturnLater(t *testing.T) {
	f := flowFixture(t)
	designOK(t, f.e.Reset(f.ctx))

	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := response(laneTerminal("submit"))
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("T-1"), nil); out.err != nil || f.task("T-1").Attempt != 2 {
		t.Fatal("first failure did not retry", out, f.task("T-1"))
	}
	returnReader(t, f)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("T-1"), nil); out.err != nil || f.task("T-1").Attempt != 3 {
		t.Fatal("second failure did not retry", out, f.task("T-1"))
	}
	returnReader(t, f)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("T-1"), nil)
	if out.err != nil {
		t.Fatal(out.err)
	}
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("T-1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatal("exhausted retries did not split", task, f.log.String())
	}
	assertChoiceNotices(t, f, []choiceNoticeWant{
		{choice: "continue", keep: true},
		{choice: "continue"},
		{choice: "split", tasks: 1},
	})
	if f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("earlier failures asked for a judgment", f.log.String())
	}
	for _, run := range runsAt(f.runs("T-1"), "capture") {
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
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := writeSubmit("t1.txt", "first\n")
		resp.Provider, resp.Model = "codex", "b"
		return resp, nil
	})
	designOK(t, f.e.implement(f.ctx, a))
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
	// The preceding real implementation has a restorable conversation and a dirty tree.
	implement := runsAt(f.runs("T-1"), "implement")[0]
	appendRestartEvent(t, f, implement.ID, agent.ModelResponse, codex.Response{Provider: "codex", Model: "b", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "old dialogue only"}}}, f.clock.Now())
	designOK(t, f.e.openStage(f.ctx, a, "merge"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.MergeRaced, `{}`, f.clock.Now()))
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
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
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	seen := make(chan codex.Request, 1)
	f.provider.set("T-1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "fresh b"), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out = f.e.attempt(f.ctx, f.task("T-1"), nil)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatal(out, f.log.String())
	}
	if f.provider.count("T-1/b") != 1 {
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
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	second := openCaptureFailure(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("T-1")), second, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a2 := f.e.newAttempt(f.task("T-1"), nil)
	a2.choiceSource = second
	designOK(t, f.e.returnAttempt(f.ctx, a2).err)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	third := openCaptureFailure(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("T-1")), third, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	returnReader(t, f)
	designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
	awaitAttempt(f, f.e.active[taskKey{"G-1", "T-1"}])
	designOK(t, f.e.collect(f.ctx))
	task := f.task("T-1")
	if task.Status != graph.ReadyStatus || task.Attempt != 4 || f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("outage stopped the Task or reasked its judgment", task, f.log.String())
	}
	if f.e.canStart() {
		t.Fatal("provider outage lost its backoff")
	}
	assertChoiceNotices(t, f, []choiceNoticeWant{
		{choice: "continue", keep: true},
		{choice: "continue"},
		{choice: "continue", fallback: true},
	})
	if f.provider.count("T-1/implementer") != 0 {
		t.Fatal("outage bypassed the choice")
	}
}

type choiceNoticeWant struct {
	choice         string
	tasks          int
	fallback, keep bool
}

func assertChoiceNotices(t *testing.T, f *fixture, want []choiceNoticeWant) {
	t.Helper()
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != len(want) {
		t.Fatalf("notices = %+v; want %d", notices, len(want))
	}
	for i, w := range want {
		n := notices[i]
		if n.Choice != w.choice || n.Fallback != w.fallback || n.Keep != w.keep || (w.tasks > 0 && n.Tasks != w.tasks) {
			t.Fatalf("notice[%d] = %+v; want %+v", i, n, w)
		}
	}
}
