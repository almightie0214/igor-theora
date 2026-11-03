package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func assertTurnPolicy(t *testing.T, req codex.Request, data json.RawMessage) {
	var snapshot []codex.Target
	designOK(t, json.Unmarshal(data, &snapshot))
	actual := append([]codex.Target{{Provider: req.Provider, Model: req.Model, Effort: req.Effort,
		ServiceTier: req.ServiceTier, ContextTokens: req.ContextTokens}}, req.Fallback...)
	for _, target := range actual {
		found := false
		for _, saved := range snapshot {
			if saved.Provider == target.Provider && saved.Model == target.Model {
				found = true
				if !reflect.DeepEqual(target, saved) {
					t.Fatalf("target policy changed: %+v != %+v", target, saved)
				}
			}
		}
		if !found {
			t.Fatalf("target not in snapshot: %+v", target)
		}
	}
}

func caseTurnReentry(t *testing.T) { synctest.Test(t, bubblecaseTurnReentry) }

func bubblecaseTurnReentry(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	a, source := turnFailure(t, f, "response", "a", "")
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	plan, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
	designOK(t, err)
	designOK(t, recordFixtureModelTurn(t, f, a, plan))
	scopeSQL(t, f, "UPDATE tasks SET status='ready',attempt=2 WHERE goal_id='g1' AND id='t1'")
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	f.setGate(gateArgs("pass"))
	child, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("t1/b", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			cancel()
			return codex.Response{}, context.Canceled
		}
		resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "still working"})
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	out := f.e.attempt(child, f.task("t1"), nil)
	if out.err != nil || out.event.Failure != graph.Interrupted {
		t.Fatal(out)
	}
	f.transition("t1", out.event)
	turnOpenAgain(t, f)
	deps := f.e.deps
	deps.Roles.Implementer = turnTestRole([]string{"changed"})
	f.e = New(deps)
	prior, err := f.e.resume(f.ctx, f.task("t1"))
	designOK(t, err)
	if prior == nil {
		t.Fatal("interrupted implementation not restored")
	}
	seen := make(chan codex.Request, 1)
	f.provider.set("t1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "finished\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out = f.e.attempt(f.ctx, f.task("t1"), prior)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("reentry = %+v; %s", out, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, seen)
	assertTurnRequest(t, req, []string{"b", "a"})
	assertTurnPolicy(t, req, plan.Chain)
}
