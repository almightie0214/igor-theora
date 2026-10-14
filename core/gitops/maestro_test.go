package gitops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMaestroDetachedWorktreeOwnership(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	for _, name := range []string{"maestro", "designer", "retro"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, ".theora", "worktrees", name)
			if err := r.AddWorktree(ctx, path, "", base); err != nil {
				t.Fatal(err)
			}
			if branch := gitTest(t, path, "branch", "--show-current"); branch != "" {
				t.Fatalf("not detached: %s", branch)
			}
			if err := r.AddWorktree(ctx, path, "", base); err == nil {
				t.Fatal("existing worktree replaced")
			}
			if err := r.RemoveWorktree(ctx, path, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path + ".owner"); !os.IsNotExist(err) {
				t.Fatalf("ownership not removed: %v", err)
			}
		})
	}
	for _, name := range []string{"integration", "arbitrary"} {
		path := filepath.Join(dir, ".theora", "worktrees", name)
		if err := r.AddWorktree(ctx, path, "", base); err == nil {
			t.Fatalf("detached path %s accepted", name)
		}
		if err := r.RemoveWorktree(ctx, path, ""); err == nil {
			t.Fatalf("detached deletion %s accepted", name)
		}
	}
	path := filepath.Join(dir, ".theora", "worktrees", "maestro")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveWorktree(ctx, path, ""); err == nil {
		t.Fatal("unowned worktree removed")
	}
}
