package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func checkInitializationCloneEmptyRemote(t *testing.T) {
	t.Parallel()
	for _, existing := range []bool{false, true} {
		name := "just-cloned"
		if existing {
			name = "existing-clone"
		}
		t.Run(name, func(t *testing.T) {
			checkInitializationEmptyRemote(t, existing)
		})
	}
}

func checkInitializationEmptyRemote(t *testing.T, existing bool) {
	ctx := context.Background()
	_, bare := cloneRemote(t, false)
	target := filepath.Join(t.TempDir(), "project")
	if existing {
		gitTest(t, filepath.Dir(target), "clone", "--", bare, target)
	} else {
		r, err := CloneBoundary(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Clone(ctx, bare, target); err != nil {
			t.Fatal(err)
		}
	}
	opened, branch, failures := InspectProject(ctx, target)
	if len(failures) != 0 || branch != "main" {
		t.Fatal(branch, failures)
	}
	if existing {
		if _, err := opened.Fetch(ctx, "origin", ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := gitTest(t, target, "for-each-ref", "refs/heads/main"); got != "" {
		t.Fatalf("empty clone already had a local head: %q", got)
	}
	if got, err := opened.TrackingHead(ctx, "origin", "main"); err != nil || got != "" {
		t.Fatalf("empty remote tracking head %q %v", got, err)
	}
	if remote, ok, err := opened.Remote(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("empty remote was not configured: %q %v %v", remote, ok, err)
	}
	commit := publishFirstCommit(t, ctx, opened, target)
	checkFirstPublication(t, opened, bare, target, commit)
}

func checkFirstPublication(t *testing.T, opened *Repo, bare, target, commit string) {
	ctx := context.Background()
	if got := gitTest(t, bare, "rev-parse", "refs/heads/main"); got != commit {
		t.Fatalf("first publication left remote head %q, want %q", got, commit)
	}
	if got := gitTest(t, target, "rev-parse", "HEAD"); got != commit {
		t.Fatalf("first publication left local head %q, want %q", got, commit)
	}
	if got, err := opened.TrackingHead(ctx, "origin", "main"); err != nil || got != commit {
		t.Fatalf("published tracking head %q %v", got, err)
	}
	if got := gitTest(t, target, "rev-parse", "--abbrev-ref", "main@{upstream}"); got != "origin/main" {
		t.Fatalf("published upstream %q", got)
	}
}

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
	if _, err := opened.LocalIndex(ctx, index, "update-ref", "--no-deref", "refs/heads/main", commit, strings.Repeat("0", 40)); err != nil {
		t.Fatal(err)
	}
	return commit
}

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
