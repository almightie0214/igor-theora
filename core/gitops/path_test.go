package gitops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// An aliased temporary-directory root exercises a configured project path that
// differs from the physical path stored by Open, without platform-specific fixtures.
func TestWorktreeThroughConfiguredProjectPath(t *testing.T) {
	t.Parallel()
	_, dir, base := repository(t)
	ctx := context.Background()
	r, err := Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	path := taskTree(t, r, dir, base)
	put(t, path, "candidate", "through configured project path\n")
	candidate := capture(t, r, path, 1)
	if got := gitTest(t, path, "rev-parse", "HEAD"); got != candidate {
		t.Fatal(got)
	}
	r, err = Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveWorktree(ctx, path, "theora/g/t/a1"); err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{path, path + ".owner"} {
		if _, err := os.Lstat(removed); !os.IsNotExist(err) {
			t.Fatalf("owned path remains after cleanup: %s: %v", removed, err)
		}
	}
	if got := gitTest(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads/theora/"); got != "" {
		t.Fatal(got)
	}
}

func TestWorktreeRejectsExternalProjectPath(t *testing.T) {
	t.Parallel()
	r, _, base := repository(t)
	_, outside, _ := repository(t)
	path := filepath.Join(outside, ".theora", "worktrees", "task")
	if err := r.AddWorktree(context.Background(), path, "theora/g/t/a1", base); err == nil {
		t.Fatal("accepted another project's reserved directory")
	}
	if err := r.RemoveWorktree(context.Background(), path, "theora/g/t/a1"); err == nil {
		t.Fatal("accepted another project's reserved directory during cleanup")
	}
	if _, err := os.Stat(filepath.Join(outside, ".theora")); !os.IsNotExist(err) {
		t.Fatalf("external project changed: %v", err)
	}
}
