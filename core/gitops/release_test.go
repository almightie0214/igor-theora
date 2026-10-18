package gitops

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func checkGitRecord(t *testing.T, executable string, result CommandResult, args ...string) {
	if result.ExitCode != 0 || len(result.Argv) < len(args)+1 || result.Argv[0] != executable || !reflect.DeepEqual(result.Argv[len(result.Argv)-len(args):], args) {
		t.Fatalf("command record: %+v, want suffix %v", result, args)
	}
}

func TestGitFetchMergeBaseRevList(t *testing.T) {
	t.Parallel()
	_, remote, base := repository(t)
	clone := t.TempDir()
	gitTest(t, clone, "clone", remote, ".")
	r, err := Open(context.Background(), clone, "main")
	if err != nil {
		t.Fatal(err)
	}
	gitTest(t, remote, "branch", "release", base)
	put(t, remote, "file", "first change\n")
	gitTest(t, remote, "commit", "-am", "first")
	put(t, remote, "file", "second change\n")
	gitTest(t, remote, "commit", "-am", "second")
	head := gitTest(t, remote, "rev-parse", "HEAD")
	ctx := context.Background()
	for _, branch := range []string{"main", "release"} {
		result, err := r.Fetch(ctx, "origin", branch)
		if err != nil {
			t.Fatal(err)
		}
		checkGitRecord(t, r.executable, result, "fetch", "--", "origin", branch)
	}
	if got := gitTest(t, clone, "rev-parse", "origin/main"); got != head {
		t.Fatal(got, head)
	}
	if got := gitTest(t, clone, "rev-parse", "HEAD"); got != base {
		t.Fatalf("fetch changed checkout: %s", got)
	}
	if got := gitTest(t, clone, "for-each-ref", "refs/heads/release"); got != "" {
		t.Fatal("fetch created local release branch", got)
	}
}

func TestGitReleaseCommandsRejectInput(t *testing.T) {
	t.Parallel()
	r, _, _ := repository(t)
	ctx := context.Background()
	for _, arg := range []string{"", "--all", "+main", "main:other", "main..other", "HEAD^", "main\n"} {
		if _, err := r.Fetch(ctx, "origin", arg); err == nil {
			t.Errorf("Fetch accepted %q", arg)
		}
	}
	for _, remote := range []string{"", "--all"} {
		if _, err := r.Fetch(ctx, remote, "main"); err == nil {
			t.Errorf("Fetch accepted remote %q", remote)
		}
	}
}

func TestGitReleaseCommandFailures(t *testing.T) {
	t.Parallel()
	r, _, _ := repository(t)
	ctx := context.Background()
	result, err := r.Fetch(ctx, "missing-remote", "main")
	if err == nil || result.ExitCode <= 0 || result.Stderr != "" || len(result.Argv) == 0 {
		t.Fatal(result, err)
	}
}

func TestReleaseDetachedWorktreeOwnership(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := filepath.Join(dir, ".theora", "worktrees", "release")
	if err := r.AddWorktree(ctx, path, "", base); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, path, "rev-parse", "HEAD"); got != base {
		t.Fatal(got)
	}
	if branch := gitTest(t, path, "branch", "--show-current"); branch != "" {
		t.Fatal("release not detached", branch)
	}
	if err := r.AddWorktree(ctx, path, "", base); err == nil {
		t.Fatal("existing release tree replaced")
	}
	// Reopening the repository must retain the ability to clean up owned trees.
	r, err := Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveWorktree(ctx, path, ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, path + ".owner"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, path, "unowned", "keep")
	if err := r.RemoveWorktree(ctx, path, ""); err == nil {
		t.Fatal("unowned release tree removed")
	}
	if _, err := os.Stat(filepath.Join(path, "unowned")); err != nil {
		t.Fatal(err)
	}
}
