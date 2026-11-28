package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func caseContextOverflow(t *testing.T) { synctest.Test(t, bubblecaseContextOverflow) }

func bubblecaseContextOverflow(t *testing.T) {
	f := flowFixture(t)
	designOK(t, f.e.Reset(f.ctx))
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "partial"})), nil
		}
		return codex.Response{}, codex.ErrContextOverflow
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("T-1"), nil)
	if out.err != nil {
		t.Fatal(out.err)
	}
	runs := runsAt(f.runs("T-1"), "implement")
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.ContextOverflow {
		t.Fatal("context source lost", runs)
	}
	checkContextChoice(t, f, runs[0].ID, out)
}

func checkContextChoice(t *testing.T, f *fixture, source int64, out outcome) {
	if out.err != nil || f.task("T-1").Attempt != 2 || f.provider.count("T-1/reviewer") != 0 {
		t.Fatal("context did not retry the next attempt", out, f.task("T-1"))
	}
	returnReader(t, f)
	if countAttemptAdvice(t, f, source, false) != 1 || countAttemptAdvice(t, f, source, true) != 1 {
		t.Fatal("source consumed more than once")
	}
	if pending, err := f.db.PendingAttemptChoice(f.ctx, ref(f.task("T-1"))); err != nil || pending != 0 {
		t.Fatal("reopen repeated context choice", pending, err)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 1 || notices[0].Choice != "continue" || notices[0].Failure != string(graph.ContextOverflow) {
		t.Fatal("context retry did not record its notice", notices)
	}
}
