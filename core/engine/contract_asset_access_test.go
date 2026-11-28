package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestAssetAccess(t *testing.T) { synctest.Test(t, bubbleTestAssetAccess) }

func bubbleTestAssetAccess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newFixture(t, []graph.Task{{ID: "T-1"}, {ID: "T-2"}}, nil)
	a := laneAttempt(t, f)
	parent := a.runID
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	step := 0
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "draft", "body": "owned content"})), nil
		}
		cancel()
		return codex.Response{}, context.Canceled
	})
	if err := f.e.implement(ctx, a); failure(err) != graph.Interrupted {
		t.Fatalf("interrupted author: %v", err)
	}
	dir := filepath.Join(f.dir, ".theora", "agent-assets", "G-1", "T-1", "a1", fmt.Sprint(parent), "skills", "implementer", "draft")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("candidate: %v %v", entries, err)
	}
	alias := "{assets}/skills/implementer/draft/" + entries[0].Name() + "/draft.md"
	continued, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 2, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.runID = continued
	continuedSpec := f.e.agentSpecWith(f.ctx, a, "implementer", f.e.settings())
	checkAssetReadRun(t, f, continuedSpec, alias, "owned content")
	other := *a
	other.task.ID = "T-2"
	other.runID = continued + 1
	otherSpec := f.e.agentSpecWith(f.ctx, &other, "implementer", f.e.settings())
	checkAssetReadRun(t, f, otherSpec, alias, "tool_error:")
	lane := &laneState{index: 1, runID: continued + 2, paths: []string{"left.txt"}}
	laneSpec := f.e.laneSpec(f.ctx, a, lane, laneInputs(), f.e.settings())
	checkAssetReadRun(t, f, laneSpec, alias, "tool_error:")
	for _, role := range []string{"implementer", "reviewer", "checker"} {
		s := f.e.roleSpec(f.ctx, a, role, f.e.settings())
		if s.AssetHome != filepath.Join(home, ".theora") {
			t.Fatalf("%s home=%q", role, s.AssetHome)
		}
	}
}

func checkAssetReadRun(t *testing.T, f *fixture, spec agent.Spec, alias, want string) {
	step := 0
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return response(toolCall("read_file", map[string]any{"path": alias})), nil
		}
		if !strings.Contains(laneRequestText(req), want) {
			t.Fatalf("continued run cannot read own candidate: %s", laneRequestText(req))
		}
		return response(laneTerminal("submit")), nil
	})
	spec.CheckSubmit, spec.SubmitNotice, spec.Sink = nil, nil, nil
	result, err := agent.Run(f.ctx, spec)
	if err != nil || result.Submit == nil {
		t.Fatalf("continued run: %+v %v", result, err)
	}
}
