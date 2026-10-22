package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkInitializationCloneWithCommit clones a bare repository that has a
// commit: the default branch arrives with its upstream configured.
func checkInitializationCloneWithCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	source, bare := cloneRemote(t, true)
	target := filepath.Join(t.TempDir(), "project")
	r, err := CloneBoundary(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Clone(ctx, bare, target); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(ctx, target, "main")
	if err != nil {
		t.Fatal(err)
	}
	if remote, ok, err := opened.Remote(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("clone had no upstream: %q %v %v", remote, ok, err)
	}
	if got, err := opened.TrackingHead(ctx, "origin", "main"); err != nil || got != gitTest(t, source, "rev-parse", "HEAD") {
		t.Fatalf("tracking head %q %v", got, err)
	}
	if got := gitTest(t, target, "symbolic-ref", "-q", "--short", "HEAD"); got != "main" {
		t.Fatalf("clone default branch %q", got)
	}
}

// checkInitializationCloneEmptyRemote clones a bare repository with no commit
// and publishes a first commit: the remote branch and its upstream then exist.
func checkInitializationCloneEmptyRemote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, bare := cloneRemote(t, false)
	target := filepath.Join(t.TempDir(), "project")
	r, err := CloneBoundary(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Clone(ctx, bare, target); err != nil {
		t.Fatal(err)
	}
	opened, _, failures := InspectProject(ctx, target)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	// An empty remote reports an empty tracking ref and a configured remote,
	// which the add procedure treats as the same state as an unborn branch.
	if got, err := opened.TrackingHead(ctx, "origin", "main"); err != nil || got != "" {
		t.Fatalf("empty remote tracking head %q %v", got, err)
	}
	if remote, ok, err := opened.Remote(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("empty remote was not configured: %q %v %v", remote, ok, err)
	}
	commit := publishFirstCommit(t, ctx, opened, target)
	if got := gitTest(t, bare, "rev-parse", "refs/heads/main"); got != commit {
		t.Fatalf("first publication left remote head %q, want %q", got, commit)
	}
	if got, err := opened.TrackingHead(ctx, "origin", "main"); err != nil || got != commit {
		t.Fatalf("published tracking head %q %v", got, err)
	}
	if got := gitTest(t, target, "rev-parse", "--abbrev-ref", "main@{upstream}"); got != "origin/main" {
		t.Fatalf("published upstream %q", got)
	}
}

// publishFirstCommit makes and publishes the first commit of a cloned empty
// remote, the way the add procedure does for an unborn branch.
func publishFirstCommit(t *testing.T, ctx context.Context, opened *Repo, target string) string {
	put(t, target, ".gitignore", ".theora/\n")
	index := filepath.Join(t.TempDir(), "index")
	for _, args := range [][]string{{"read-tree", "--empty"}, {"add", "--", ".gitignore"}} {
		if _, err := opened.LocalIndex(ctx, index, args...); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := opened.LocalIndex(ctx, index, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	commit, err := opened.LocalIndex(ctx, index, "-c", "user.name=Theora", "-c", "user.email=theora@local", "commit-tree", tree, "-m", "Theora project add")
	if err != nil {
		t.Fatal(err)
	}
	if err := opened.PushCommit(ctx, "origin", commit, "main"); err != nil {
		t.Fatal(err)
	}
	return commit
}

// checkInitializationCloneAbsentRepository reports an address that names no
// repository by its cause name, without repeating the address.
func checkInitializationCloneAbsentRepository(t *testing.T) {
	t.Parallel()
	address := filepath.Join(t.TempDir(), "absent.git")
	target := filepath.Join(t.TempDir(), "project")
	r, err := CloneBoundary(target)
	if err != nil {
		t.Fatal(err)
	}
	err = r.Clone(context.Background(), address, target)
	if err == nil || !strings.Contains(err.Error(), "repository_not_found") || strings.Contains(err.Error(), address) {
		t.Fatalf("absent repository error %v", err)
	}
	for _, refused := range []string{"-address", "+address"} {
		if err := r.Clone(context.Background(), refused, target); err == nil || strings.Contains(err.Error(), refused) {
			t.Fatalf("refused address %q: %v", refused, err)
		}
	}
	if err := r.Clone(context.Background(), "", target); err == nil || !strings.Contains(err.Error(), "option") {
		t.Fatalf("empty address: %v", err)
	}
}

// cloneRemote builds a bare repository serving as the address of a clone, with
// one commit on main when committed is true.
func cloneRemote(t *testing.T, committed bool) (string, string) {
	source := t.TempDir()
	gitTest(t, source, "init", "-b", "main")
	if committed {
		put(t, source, "file", "base\n")
		gitTest(t, source, "add", "-A")
		gitTest(t, source, "commit", "-m", "initial")
	}
	bare := filepath.Join(t.TempDir(), "remote.git")
	gitTest(t, source, "clone", "--bare", source, bare)
	if _, err := os.Stat(bare); err != nil {
		t.Fatal(err)
	}
	return source, bare
}
