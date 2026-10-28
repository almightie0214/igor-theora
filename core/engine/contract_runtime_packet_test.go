package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

type runtimeFailGit struct {
	Git
	method string
}

func (g runtimeFailGit) CommitExists(ctx context.Context, id string) (bool, error) {
	if g.method == "exists" {
		return false, errors.New("lookup failed")
	}
	return g.Git.CommitExists(ctx, id)
}

func (g runtimeFailGit) IsAncestor(ctx context.Context, from, to string) (bool, error) {
	if g.method == "ancestor" {
		return false, errors.New("lookup failed")
	}
	return g.Git.IsAncestor(ctx, from, to)
}

func TestRuntimePacket(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "dep"}, {ID: "t1"}}, []graph.Edge{{From: "dep", To: "t1"}})
	old := f.base
	merged := f.commit(map[string]string{"code.txt": "dependency"})
	newer := f.commit(map[string]string{"later.txt": "newer"})
	f.transition("dep", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("dep", graph.Event{Kind: graph.AttemptStarted})
	f.transition("dep", graph.Event{Kind: graph.AttemptMerged, Commit: merged})
	a := f.e.newAttempt(f.task("t1"), nil)
	a.base, a.worktree = newer, f.dir
	a.packet.TaskID = "t1"
	f.e.deps.TheoraRules = true
	revision := newer
	f.e.deps.Revision = func() string { return revision }
	for _, tc := range []struct {
		name, revision, method, want string
	}{
		{"included", newer, "", "included"},
		{"older running code", old, "", "not_included"},
		{"invalid revision", "", "", "unknown"},
		{"missing object", strings.Repeat("a", 40), "", "unknown"},
		{"existence error", newer, "exists", "unknown"},
		{"ancestry error", newer, "ancestor", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			revision = tc.revision
			f.e.deps.Git = runtimeFailGit{Git: f.git, method: tc.method}
			for _, role := range []string{"implementer", "reviewer"} {
				spec := f.e.agentSpec(f.ctx, a, role)
				runtimeRequest(t, f, spec, tc.revision, "g1/dep: merged_commit "+merged, tc.want)
			}
		})
	}
	f.e.deps.Git = f.git
	revision = newer
	scopeSQL(t, f, "UPDATE tasks SET merged_commit=? WHERE goal_id=? AND id=?", strings.Repeat("b", 40), "g1", "dep")
	requireText(t, f.e.agentSpec(f.ctx, a, "implementer").Packet, strings.Repeat("b", 40)+"; unknown")
	scopeSQL(t, f, "UPDATE tasks SET merged_commit=? WHERE goal_id=? AND id=?", "", "g1", "dep")
	requireText(t, f.e.agentSpec(f.ctx, a, "implementer").Packet, "merged_commit ; unknown")
	scopeSQL(t, f, "UPDATE tasks SET merged_commit=? WHERE goal_id=? AND id=?", merged, "g1", "dep")
	cancelled, cancel := context.WithCancel(f.ctx)
	cancel()
	requireText(t, f.e.runtimePacket(cancelled, a), "Direct dependencies: unknown", "lookup failed")
	revision = old
	first := f.e.agentSpec(f.ctx, a, "implementer")
	runtimeRequest(t, f, first, old, merged, "not_included")
	firstReview := f.e.agentSpec(f.ctx, a, "reviewer")
	runtimeRequest(t, f, firstReview, old, merged, "not_included")
	a.conversation = &agent.Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: first.Packet}}}
	a.feedback = "# Round\nContinue"
	revision = newer
	next := f.e.agentSpec(f.ctx, a, "implementer")
	runtimeRequest(t, f, next, newer, merged, "included")
	a.reviewPrior = &reviewContinuation{conversation: a.conversation, message: "# Round\nReview"}
	nextReview := f.e.agentSpec(f.ctx, a, "reviewer")
	runtimeRequest(t, f, nextReview, newer, merged, "included")
	lane := &laneState{index: 1, paths: []string{"lane.txt"}}
	laneSpec := f.e.laneSpec(f.ctx, a, lane, []agent.Lane{{Paths: lane.paths, Brief: "edit"}}, f.e.settings())
	runtimeRequest(t, f, laneSpec, newer, merged, "included")
	f.e.deps.TheoraRules = false
	if strings.Contains(f.e.agentSpec(f.ctx, a, "implementer").Packet, "# Engine revision") {
		t.Fatal("external project received repository-specific observation")
	}
}

func runtimeRequest(t *testing.T, f *fixture, spec agent.Spec, revision, merged, want string) {
	f.provider.set("t1/"+spec.Model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		last := req.Items[len(req.Items)-1].Text
		requireText(t, last, "# Engine revision", "BinaryRevision: "+revision, merged+"; "+want)
		if spec.Role == "reviewer" {
			return passReview(), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "checked", "tests_run": []string{}})), nil
	})
	spec.Provider, spec.Sink = f.provider, nil
	spec.CheckSubmit, spec.SubmitNotice, spec.Join, spec.Close = nil, nil, nil, nil
	if _, err := agent.Run(f.ctx, spec); err != nil {
		t.Fatalf("run %s: %v", spec.Role, err)
	}
}
