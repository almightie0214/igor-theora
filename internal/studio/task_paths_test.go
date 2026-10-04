package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTaskPathsIndependentAndPreserved(t *testing.T) {
	ctx := context.Background()
	root, scratch := t.TempDir(), t.TempDir()
	a, err := PlanTaskPaths(root, scratch, "project", "goal", "a", "workflow-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := PlanTaskPaths(root, scratch, "project", "goal", "a", "workflow-b")
	if err != nil || a.Worktrees == b.Worktrees || a.Scratch == b.Scratch {
		t.Fatal(a, b, err)
	}
	denied := errors.New("not reserved")
	if err = AllocateTaskPaths(ctx, a, func(context.Context, string) error { return denied }); !errors.Is(err, denied) {
		t.Fatal(err)
	}
	if _, err = os.Stat(a.Worktrees); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created before reservation")
	}
	authorize := func(_ context.Context, path string) error {
		if path != a.Worktrees && path != a.Scratch {
			t.Fatal("unplanned allocation", path)
		}
		return nil
	}
	if err = AllocateTaskPaths(ctx, a, authorize); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Worktrees, "dirty.txt")
	if err = os.WriteFile(path, []byte("unfinished work"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = AllocateTaskPaths(ctx, a, authorize); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "unfinished work" {
		t.Fatal("continuation changed existing work", string(raw), err)
	}
}
