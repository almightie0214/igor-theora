package engine

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestSpecCarriesAllowed(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	e := New(deps)
	for _, allowed := range [][]string{nil, {}, {"core/agent/", "docs/exact.md", `roles\implementer\`}} {
		a := &attemptState{task: graph.Task{GoalID: "g1", ID: "t1", Allowed: allowed, Touches: []string{"outside.txt"}}, worktree: deps.ProjectPath, round: 1}
		spec := e.agentSpec(context.Background(), a, "implementer")
		if len(allowed) == 0 {
			if spec.Allowed != nil || spec.AllowedPath != nil {
				t.Fatalf("empty allowed produced rules: %+v", spec)
			}
			continue
		}
		if !reflect.DeepEqual(spec.Allowed, allowed) || spec.AllowedPath == nil {
			t.Fatalf("allowed=%v predicate=%v", spec.Allowed, spec.AllowedPath != nil)
		}
		for _, path := range []string{"core/agent/loop.go", "./core/agent/loop.go", "core//agent//loop.go", "core/agent/not_touched.go", "core/engine/stages.go", "docs/exact.md", "docs/exact.md.bak", `roles\implementer\agent.md`, "roles/implementer/agent.md", "outside.txt"} {
			if got, want := spec.AllowedPath(path), graph.CoversPath(allowed, path); got != want {
				t.Errorf("path=%q got=%v want=%v", path, got, want)
			}
		}
		for _, role := range []string{"reviewer", "maestro", "briefer", "designer"} {
			other := e.agentSpec(context.Background(), a, role)
			if other.Allowed != nil || other.AllowedPath != nil {
				t.Errorf("%s received implementer scope", role)
			}
		}
	}
}
