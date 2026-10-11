package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Stop at the first provider request, before any tools can inspect a worktree.
func capturedPacketRequest(t *testing.T, e *Engine, a *attemptState, role string) codex.Request {
	ctx := context.Background()
	stage := "implement"
	if role == "reviewer" {
		stage = "review"
	}
	a.stage = stage
	var err error
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID, Attempt: a.task.Attempt, Round: a.round, Stage: stage, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.packet.TaskID = a.task.ID
	p := e.deps.Provider.(*testProvider)
	p.set(a.task.ID+"/"+agentModel(e.settings(), role).Model, func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	_, err = agent.Run(ctx, e.agentSpec(ctx, a, role))
	if failure(err) != graph.ProviderUnavailable {
		t.Fatalf("request did not reach provider: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		t.Fatal("request missing")
	}
	return p.requests[len(p.requests)-1]
}

func TestServiceTierReachesRequest(t *testing.T) {
	t.Parallel()
	for _, tiers := range []struct{ implementer, reviewer string }{
		{"priority", "default"},
		{" arbitrary value ", ""},
		{"", "priority"},
	} {
		t.Run(tiers.implementer+"/"+tiers.reviewer, func(t *testing.T) {
			t.Parallel()
			deps := newPacketDeps(t, oneTask())
			deps.Roles.Implementer.ServiceTier, deps.Roles.Reviewer.ServiceTier = tiers.implementer, tiers.reviewer
			e := New(deps)
			a := &attemptState{task: graph.Task{GoalID: "g1", ID: "t1", Attempt: 1}, worktree: deps.ProjectPath, round: 1}
			for _, role := range []string{"implementer", "reviewer"} {
				want := tiers.implementer
				if role == "reviewer" {
					want = tiers.reviewer
				}
				req := capturedPacketRequest(t, e, a, role)
				if req.Model != role || req.ServiceTier != want {
					t.Errorf("%s request model=%q ServiceTier=%q; want %q", role, req.Model, req.ServiceTier, want)
				}
			}
		})
	}
}
