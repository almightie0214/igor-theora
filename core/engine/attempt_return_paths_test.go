package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func returnSource(t *testing.T, f *fixture) (*attemptState, int64) {
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.EmptyCandidate, `{}`, f.clock.Now()))
	return a, source
}

func checkAttemptReturnCompare(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnCompare) }

func bubblecheckAttemptReturnCompare(t *testing.T) {
	f := newCompareFixture(t, "T-1")
	a, source := returnSource(t, f)
	before := a.task.Compare
	a.choiceSource = source
	out := f.e.returnAttempt(f.ctx, a)
	designOK(t, out.err)
	if f.task("T-1").Compare != before || f.task("T-1").Attempt != 2 {
		t.Fatal(out, f.task("T-1"))
	}
	returnReader(t, f)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	seen := make(chan codex.Request, 1)
	f.provider.set("T-1/arm-a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "new answer"), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out = f.e.attempt(f.ctx, f.task("T-1"), nil)
	if out.err != nil || out.event.Kind != graph.ReviewPassed {
		t.Fatal(out)
	}
	req := awaitSignal(t, f.waitCtx, seen)
	if req.Model != "arm-a" || !strings.Contains(req.CacheKey, "a2") || strings.Contains(requestText(req), "# Restart") {
		t.Fatal("compare lost fixed fresh attempt", req)
	}
	designOK(t, f.e.applyCompleted(f.ctx, f.task("T-1"), out))
	returnReader(t, f)
	if task := f.task("T-1"); task.Compare != before || task.Status != graph.Done || task.Attempt != 2 {
		t.Fatal("new initialization changed completed fixed comparison", task)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 1 || notices[0].Choice != string(graph.ChoiceRetry) || notices[0].Fallback {
		t.Fatal("comparison arm did not record its retry", notices)
	}
}
