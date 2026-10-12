package engine

import (
	"encoding/json"
	"os"
	"path/filepath"

	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestMaestroAddGoalSuggestsTouches(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	name := "docs/suggest.md"
	if err := os.MkdirAll(filepath.Join(f.dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, filepath.FromSlash(name)), []byte("spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f.gitCmd("add", name)
	f.gitCmd("commit", "-m", "Candidate path")
	// A working-tree-only file must not be suggested.
	if err := os.WriteFile(filepath.Join(f.dir, "untracked.go"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	a := maestroActions{f.ctx, f.e, graph.TaskRef{GoalID: "g1", ID: "t1"}}
	data, err := json.Marshal(map[string]any{"id": "new", "title": "New", "spec": "docs/", "tasks": []map[string]any{{"id": "t", "title": "Task", "spec": "`docs/suggest.md` untracked.go docs/missing.md"}}})
	if err != nil {
		t.Fatal(err)
	}
	err = a.AddGoal(data)
	if err == nil || !strings.Contains(err.Error(), "후보: docs/suggest.md, docs/") || strings.Contains(err.Error(), "untracked.go") || strings.Contains(err.Error(), "missing.md") {
		t.Fatalf("refusal: %v", err)
	}
	goals, err := f.db.Goals(f.ctx)
	if err != nil || len(goals) != 1 {
		t.Fatalf("registered refused Goal: %+v %v", goals, err)
	}
}
