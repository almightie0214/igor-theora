package gitops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotCommit(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "staged\n")
	gitTest(t, path, "add", "file")
	put(t, path, "file", "submitted unstaged\n")
	put(t, path, "new.txt", "submitted untracked\n")
	index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	branch := gitTest(t, path, "symbolic-ref", "HEAD")
	refs := gitTest(t, dir, "for-each-ref", "--format=%(refname) %(objectname)")
	tree, _, err := r.SubmitTree(ctx, path, base)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := r.SnapshotCommit(ctx, tree, base)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "show", "-s", "--format=%T %P", snapshot); got != tree+" "+base {
		t.Fatal("snapshot tree or parent", got)
	}
	// Later implementer edits must not change the submitted snapshot.
	put(t, path, "file", "later edit\n")
	checkSnapshotCheckout(t, r, dir, snapshot)
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("snapshot changed original index", err)
	}
	if gitTest(t, path, "rev-parse", "HEAD") != base || gitTest(t, path, "symbolic-ref", "HEAD") != branch || gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("snapshot changed original HEAD or branch")
	}
	if got := gitTest(t, dir, "for-each-ref", "--format=%(refname) %(objectname)"); got != refs {
		t.Fatal("snapshot created or moved refs", got)
	}
	if data, err := os.ReadFile(filepath.Join(path, "file")); err != nil || string(data) != "later edit\n" {
		t.Fatal("snapshot cleanup changed source worktree", string(data), err)
	}
	t.Run("names", func(t *testing.T) { checkSnapshotNames(t, r, dir, snapshot) })
	t.Run("errors", func(t *testing.T) { checkSnapshotErrors(t, r, tree, base) })
}

func checkSnapshotCheckout(t *testing.T, r *Repo, dir, snapshot string) {
	ctx := context.Background()
	cli := filepath.Join(dir, ".theora", "tmp", "run-7-cli")
	if err := r.AddWorktree(ctx, cli, "", snapshot); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"file": "submitted unstaged\n", "new.txt": "submitted untracked\n"} {
		if data, err := os.ReadFile(filepath.Join(cli, name)); err != nil || string(data) != want {
			t.Fatalf("snapshot %s = %q, %v", name, data, err)
		}
	}
	put(t, cli, "file", "CLI edits\n")
	if err := r.RemoveWorktree(ctx, cli, ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{cli, cli + ".owner"} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Fatal("snapshot worktree remains", name, err)
		}
	}
}

func checkSnapshotNames(t *testing.T, r *Repo, dir, snapshot string) {
	ctx := context.Background()
	for _, name := range []string{"run-8-gate-base", "run-8-cli"} {
		path := filepath.Join(dir, ".theora", "tmp", name)
		if err := r.AddWorktree(ctx, path, "", snapshot); err != nil {
			t.Fatal("allowed temporary name", name, err)
		}
		if err := r.RemoveWorktree(ctx, path, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"run-8-other", "run-8", "run-0-cli", "run-08-cli", "run--8-cli", "run-8-cli-gate-base", "run-8-gate-base-cli", "run-8-cli-extra"} {
		path := filepath.Join(dir, ".theora", "tmp", name)
		if err := r.AddWorktree(ctx, path, "", snapshot); err == nil {
			t.Fatal("accepted invalid temporary name", name)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("invalid name created directory", name, err)
		}
		if err := r.RemoveWorktree(ctx, path, ""); err == nil {
			t.Fatal("accepted invalid removal name", name)
		}
	}
}

func checkSnapshotErrors(t *testing.T, r *Repo, tree, base string) {
	ctx := context.Background()
	for _, row := range [][2]string{{"HEAD", base}, {tree, "HEAD"}, {base, base}, {tree, tree}, {strings.Repeat("0", len(tree)), base}, {tree, strings.Repeat("0", len(base))}} {
		if got, err := r.SnapshotCommit(ctx, row[0], row[1]); err == nil || got != "" {
			t.Fatal("accepted invalid tree or parent", row, got, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.SnapshotCommit(canceled, tree, base); !errors.Is(err, context.Canceled) {
		t.Fatal("snapshot cancellation lost", err)
	}
}
