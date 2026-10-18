package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseNextAttemptInheritsTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "kept\n"), nil
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a2", "t1.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("inherited file = %q, %v", data, err)
		}
		requireText(t, req.Items[0].Text, "# Previous attempt", "Inherited worktree:", "Failure: gate_failed")
		if strings.Contains(req.Items[0].Text, "Salvage patch") || strings.Contains(req.Items[0].Text, "+kept") {
			t.Error("inherited packet included salvage body")
		}
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if f.task("t1").Attempt != 2 {
		t.Fatalf("next attempt did not run: %+v", f.task("t1"))
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1")); !os.IsNotExist(err) {
		t.Fatalf("old attempt path remained after move: %v", err)
	}
	assertUnchangedHead(t, f)
	assertMoveJSON(t, f)
}

func assertMoveJSON(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "prepare") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind != "note" || !strings.Contains(event.Payload, `"inherit_move"`) || strings.Contains(event.Payload, "inherit_move_done") {
				continue
			}
			var wrapped struct {
				Move map[string]any `json:"inherit_move"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &wrapped); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"from", "to", "from_branch", "to_branch", "commit", "journal_run"} {
				if _, ok := wrapped.Move[key]; !ok {
					t.Fatalf("persisted move note missing %s: %s", key, event.Payload)
				}
			}
			return
		}
	}
	t.Fatal("inherit_move note missing")
}

func assertUnchangedHead(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "capture") {
		if run.Attempt == 2 && strings.Contains(run.Result, `"unchanged":true`) && strings.Contains(run.Result, `"candidate_commit":"`) {
			return
		}
	}
	t.Fatal("unchanged inherited head was not the candidate")
}

func caseInheritRejectsMismatchedHead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	path, _ := f.e.taskTree(f.task("t1"), 1)
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	g.state.setHead(path, f.base)
	err := fakeWriteTree(path, g.state.commits[f.base].files)
	g.state.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f.setGate(gateArgs("pass"))
	f.moveMain("HEAD")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 && strings.Contains(req.Items[0].Text, "Inherited worktree:") {
			t.Error("mismatched head was inherited")
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	requireText(t, f.log.String(), "inherit skipped", "recorded commit is not an ancestor of HEAD")
	if strings.TrimSpace(f.fileAt(f.remoteHead(), "t1.txt")) != "fresh" {
		t.Fatal("fallback did not create a new candidate")
	}
}
