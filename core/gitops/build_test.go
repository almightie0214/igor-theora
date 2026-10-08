package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildDetachedWorktreeAndCommitCheck(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	blob := gitTest(t, dir, "rev-parse", base+":file")
	for _, tc := range []struct {
		revision string
		exists   bool
	}{{base, true}, {blob, false}, {strings.Repeat("a", 40), false}, {"", false}, {"HEAD", false}} {
		exists, err := r.CommitExists(ctx, tc.revision)
		if err != nil || exists != tc.exists {
			t.Fatalf("revision=%s exists=%t err=%v", tc.revision, exists, err)
		}
	}
	path := filepath.Join(dir, ".theora", "worktrees", "build")
	if err := r.AddWorktree(ctx, path, "", base); err != nil {
		t.Fatal(err)
	}
	if gitTest(t, path, "branch", "--show-current") != "" || gitTest(t, path, "rev-parse", "HEAD") != base {
		t.Fatal("wrong detached build tree")
	}
	if err := r.RemoveWorktree(ctx, path, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("owner not deleted: %v", err)
	}
}

func TestBuildDiffRestrictedPaths(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	for _, path := range []string{"docs/note.md", "core/engine/change.go", "cmd/theora/change.go", "go.mod", "go.sum"} {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("change\n"), 0600); err != nil {
			t.Fatal(err)
		}
		gitTest(t, dir, "add", path)
		gitTest(t, dir, "commit", "-qm", "Change build path")
		head := gitTest(t, dir, "rev-parse", "HEAD")
		changed, err := r.BuildChanged(ctx, base, head)
		if err != nil || changed == strings.HasPrefix(path, "docs/") {
			t.Fatalf("path=%s changed=%t err=%v", path, changed, err)
		}
		base = head
	}
	if _, err := r.BuildChanged(ctx, "HEAD", base); err == nil {
		t.Fatal("non-object-id diff accepted")
	}
}
