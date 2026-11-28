package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseTurnReentry(t *testing.T) {
	for _, row := range []struct {
		name        string
		chain, want []string
	}{
		{"unchanged", []string{"a", "b"}, []string{"b", "a"}},
		{"changed", []string{"changed"}, []string{"changed"}},
	} {
		t.Run(row.name, parallelFixtureBubble(func(t *testing.T) {
			checkTurnReentry(t, row.chain, row.want)
		}))
	}
}

func checkTurnReentry(t *testing.T, chain, want []string) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a, source := turnFailure(t, f, "response", "a", "")
	a.modelTurn = &store.ModelTurn{Step: 1, Keep: true}
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	plan, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
	designOK(t, err)
	designOK(t, recordFixtureModelTurn(t, f, a, plan))
	scopeSQL(t, f, "UPDATE tasks SET status='ready',attempt=2 WHERE goal_id='G-1' AND id='T-1'")
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	f.setGate(gateArgs("pass"))
	child, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("T-1/b", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			cancel()
			return codex.Response{}, context.Canceled
		}
		resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "still working"})
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	out := f.e.attempt(child, f.task("T-1"), nil)
	if out.err != nil || out.event.Failure != graph.Interrupted {
		t.Fatal(out)
	}
	f.transition("T-1", out.event)
	turnOpenAgain(t, f)
	deps := f.e.deps
	deps.Roles.Implementer = turnTestRole(chain)
	f.e = New(deps)
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	designOK(t, err)
	if prior == nil {
		t.Fatal("interrupted implementation not restored")
	}
	seen := make(chan codex.Request, 1)
	f.provider.set("T-1/"+want[0], func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "finished\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out = f.e.attempt(f.ctx, f.task("T-1"), prior)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("reentry = %+v; %s", out, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, seen)
	assertTurnRequest(t, req, want, deps.Roles.Implementer)
}
