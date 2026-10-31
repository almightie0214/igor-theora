package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseContextOverflow(t *testing.T) {
	f := flowFixture(t)
	designOK(t, f.e.Reset(f.ctx))
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "partial"})), nil
		}
		return codex.Response{}, codex.ErrContextOverflow
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Kind: failure", "context_overflow")
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("t1"), nil)
	if out.err != nil {
		t.Fatal(out.err)
	}
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.ContextOverflow {
		t.Fatal("context source lost", runs)
	}
	checkContextChoice(t, f, runs[0].ID, out)
}

func checkContextChoice(t *testing.T, f *fixture, source int64, out outcome) {
	if !out.choice || f.task("t1").Attempt != 2 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("context did not use failure choice", out, f.task("t1"))
	}
	returnReader(t, f)
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_advice") != 1 || countAttemptNotes(events, "attempt_applied") != 1 {
		t.Fatal("source consumed more than once", events)
	}
	if pending, err := f.db.PendingAttemptChoice(f.ctx, ref(f.task("t1"))); err != nil || pending != 0 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("reopen repeated context choice", pending, err)
	}
}
