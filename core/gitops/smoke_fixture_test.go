package gitops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkRevertCommit(t *testing.T, mode string) {
	t.Parallel()
	r, dir, from, to := revertRange(t, mode)
	ctx := context.Background()
	put(t, dir, "later", "later main change\n")
	gitTest(t, dir, "add", "later")
	gitTest(t, dir, "commit", "-qm", "later main")
	later := gitTest(t, dir, "rev-parse", "HEAD")
	put(t, dir, "file", "user staged\n")
	gitTest(t, dir, "add", "file")
	put(t, dir, "file", "user unstaged\n")
	indexPath := filepath.Join(dir, ".git", "index")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	refs := gitTest(t, dir, "show-ref")
	commit, err := r.RevertCommit(ctx, from, to, "Revert g/t")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "show", "-s", "--format=%P%n%B", commit); got != to+"\nRevert g/t" {
		t.Fatal("parent/message", got)
	}
	checkRevertTree(t, r, commit, to)
	checkRevertErrors(t, r, from, to)
	after, err := os.ReadFile(indexPath)
	if err != nil || !bytes.Equal(after, index) {
		t.Fatal("user index changed", err)
	}
	if gitTest(t, dir, "show-ref") != refs || gitTest(t, dir, "rev-parse", "HEAD") != later {
		t.Fatal("refs/HEAD changed")
	}
	if got, err := os.ReadFile(filepath.Join(dir, "file")); err != nil || string(got) != "user unstaged\n" {
		t.Fatal("user worktree changed", err)
	}
	if paths, err := filepath.Glob(filepath.Join(dir, ".theora", "index-*")); err != nil || len(paths) != 0 {
		t.Fatal("temporary index remains", paths, err)
	}
	checkRevertMainMerge(t, r, dir, commit, later)
}

func revertRange(t *testing.T, mode string) (*Repo, string, string, string) {
	r, dir, _ := repository(t)
	ctx := context.Background()
	for name, value := range map[string]string{"theora.budget.json": "old budget\n", "docs/design/x.md": "old design\n", "docs/design/deleted.md": "old record\n"} {
		put(t, dir, name, value)
	}
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "records")
	base := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "round one\n")
	capture(t, r, path, 1)
	for name, value := range map[string]string{"file": "landed\n", "theora.budget.json": "new budget\n", "docs/design/x.md": "new design\n", "docs/design/added.md": "new record\n"} {
		put(t, path, name, value)
	}
	if err := os.Remove(filepath.Join(path, "docs/design/deleted.md")); err != nil {
		t.Fatal(err)
	}
	candidate := capture(t, r, path, 2)
	put(t, dir, "sync", "main before landing\n")
	gitTest(t, dir, "add", "sync")
	gitTest(t, dir, "commit", "-qm", "advance main")
	from := gitTest(t, dir, "rev-parse", "HEAD")
	var to string
	if mode == "fast-forward" {
		if files, err := r.MergeHead(ctx, path, from); err != nil || len(files) != 0 {
			t.Fatal("capture sync", files, err)
		}
		to = gitTest(t, path, "rev-parse", "HEAD")
		if parents := gitTest(t, path, "show", "-s", "--format=%P", to); parents != candidate+" "+from {
			t.Fatal("capture sync parents", parents)
		}
	} else {
		integration, err := r.PrepareIntegration(ctx)
		if err != nil {
			t.Fatal(err)
		}
		to, err = r.Merge(ctx, integration, from, candidate)
		if err != nil {
			t.Fatal(err)
		}
		if parents := gitTest(t, integration, "show", "-s", "--format=%P", to); parents != from+" "+candidate {
			t.Fatal("landing parents", parents)
		}
	}
	gitTest(t, dir, "merge", "--ff-only", to)
	return r, dir, from, to
}

func checkRevertTree(t *testing.T, r *Repo, commit, to string) {
	ctx := context.Background()
	if files, err := r.ChangedFiles(ctx, to, commit); err != nil || !reflect.DeepEqual(files, []string{"file"}) {
		t.Fatal("inverse diff", files, err)
	}
	for name, want := range map[string]string{"file": "base\n", "sync": "main before landing\n", "theora.budget.json": "new budget\n", "docs/design/x.md": "new design\n", "docs/design/added.md": "new record\n"} {
		if got, err := r.FileAt(ctx, commit, name); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
	if _, err := r.FileAt(ctx, commit, "docs/design/deleted.md"); !errors.Is(err, ErrFileNotFound) {
		t.Fatal("deleted record returned", err)
	}
}

func checkRevertErrors(t *testing.T, r *Repo, from, to string) {
	for _, bounds := range [][2]string{{"HEAD", to}, {from, "--bad"}, {strings.Repeat("0", 40), to}, {from, strings.Repeat("0", 40)}} {
		if id, err := r.RevertCommit(context.Background(), bounds[0], bounds[1], "invalid"); err == nil || id != "" {
			t.Fatalf("invalid range %v = %s, %v", bounds, id, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if id, err := r.RevertCommit(ctx, from, to, "canceled"); !errors.Is(err, context.Canceled) || id != "" {
		t.Fatal("cancellation", id, err)
	}
}

func checkRevertMainMerge(t *testing.T, r *Repo, dir, commit, later string) {
	ctx := context.Background()
	clean := filepath.Join(dir, ".theora", "worktrees", "g--clean--a1")
	if err := r.AddWorktree(ctx, clean, "theora/g/clean/a1", commit); err != nil {
		t.Fatal(err)
	}
	if files, err := r.MergeHead(ctx, clean, later); err != nil || len(files) != 0 {
		t.Fatal("later main merge", files, err)
	}
	for name, want := range map[string]string{"file": "base\n", "later": "later main change\n", "theora.budget.json": "new budget\n"} {
		if got, err := os.ReadFile(filepath.Join(clean, name)); err != nil || string(got) != want {
			t.Fatal(name, string(got), err)
		}
	}
	changed := filepath.Join(dir, ".theora", "worktrees", "g--changed--a1")
	if err := r.AddWorktree(ctx, changed, "theora/g/changed/a1", later); err != nil {
		t.Fatal(err)
	}
	put(t, changed, "file", "later same-line change\n")
	head := capture(t, r, changed, 1)
	if files, err := r.MergeHead(ctx, clean, head); err != nil || !reflect.DeepEqual(files, []string{"file"}) || !r.PendingMerge(ctx, clean) {
		t.Fatal("expected conflict", files, err)
	}
	data, err := os.ReadFile(filepath.Join(clean, "file"))
	if err != nil || !bytes.Contains(data, []byte("<<<<<<<")) || !bytes.Contains(data, []byte("=======")) || !bytes.Contains(data, []byte(">>>>>>>")) {
		t.Fatal("missing conflict markers", string(data), err)
	}
}

func put(t *testing.T, dir, name, data string) {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func repository(t *testing.T) (*Repo, string, string) {
	dir := t.TempDir()
	gitTest(t, dir, "init", "-b", "main")
	gitTest(t, dir, "config", "core.autocrlf", "false")
	put(t, dir, ".gitignore", ".theora/\nignored\n")
	put(t, dir, "file", "base\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-m", "initial")
	r, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	return r, dir, gitTest(t, dir, "rev-parse", "HEAD")
}

func taskTree(t *testing.T, r *Repo, dir, base string) string {
	path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
	if err := r.AddWorktree(context.Background(), path, "theora/g/t/a1", base); err != nil {
		t.Fatal(err)
	}
	return path
}

func capture(t *testing.T, r *Repo, path string, round int) string {
	commit, err := r.Capture(context.Background(), path, Message{Summary: "implement task", Task: "g/t", Attempt: 1, Round: round})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}
