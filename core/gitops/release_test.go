package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func checkGitRecord(t *testing.T, result CommandResult, args ...string) {
	if result.ExitCode != 0 || len(result.Argv) < len(args)+1 || result.Argv[0] != "git" || !reflect.DeepEqual(result.Argv[len(result.Argv)-len(args):], args) {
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
	first := gitTest(t, remote, "rev-parse", "HEAD")
	put(t, remote, "file", "second change\n")
	gitTest(t, remote, "commit", "-am", "second")
	head := gitTest(t, remote, "rev-parse", "HEAD")
	ctx := context.Background()
	for _, branch := range []string{"main", "release"} {
		result, err := r.Fetch(ctx, "origin", branch)
		if err != nil {
			t.Fatal(err)
		}
		checkGitRecord(t, result, "fetch", "--", "origin", branch)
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
	got, result, err := r.MergeBase(ctx, "origin/release", head)
	if err != nil || got != base || result.Stdout != base+"\n" {
		t.Fatal(got, result, err)
	}
	checkGitRecord(t, result, "merge-base", "--", "origin/release", head)
	commits, result, err := r.RevList(ctx, "origin/release", head)
	if err != nil || !reflect.DeepEqual(commits, []string{head, first}) {
		t.Fatal(commits, result, err)
	}
	checkGitRecord(t, result, "rev-list", "origin/release.."+head)
	if commits, _, err := r.RevList(ctx, head, head); err != nil || len(commits) != 0 {
		t.Fatal(commits, err)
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
		if _, _, err := r.MergeBase(ctx, arg, "HEAD"); err == nil {
			t.Errorf("MergeBase accepted %q", arg)
		}
		if _, _, err := r.RevList(ctx, "HEAD", arg); err == nil {
			t.Errorf("RevList accepted %q", arg)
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
	if _, result, err := r.MergeBase(ctx, "missing-ref", "HEAD"); err == nil || result.ExitCode <= 0 || result.Stderr != "" {
		t.Fatal(result, err)
	}
	if _, result, err := r.RevList(ctx, "HEAD", "missing-ref"); err == nil || result.ExitCode <= 0 || result.Stderr != "" {
		t.Fatal(result, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, result, err := r.RevList(ctx, "HEAD", "HEAD"); !errors.Is(err, context.Canceled) || result.ExitCode != -1 {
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
