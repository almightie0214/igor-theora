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

func checkAdvanceBranchCreatesFastForwardsAndRefusesRewind(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "next\n")
	next := capture(t, r, path, 1)
	if _, err := r.AdvanceBranch(ctx, "main", next, base); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AdvanceBranch(ctx, "main", next, base); err == nil {
		t.Fatal("accepted stale expected head")
	}
	if _, err := r.AdvanceBranch(ctx, "main", base, next); err == nil {
		t.Fatal("accepted rewind")
	}
	if got := gitTest(t, dir, "rev-parse", "HEAD"); got != next {
		t.Fatal(got)
	}
}

func checkBuildHistory(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			gitTest(t, dir, "init", "-b", "main", "--object-format="+format)
			put(t, dir, "core/change.go", "base\n")
			gitTest(t, dir, "add", ".")
			gitTest(t, dir, "commit", "-qm", "base")
			base := gitTest(t, dir, "rev-parse", "HEAD")
			put(t, dir, "core/change.go", "failed\n")
			gitTest(t, dir, "commit", "-qam", "failed binary")
			failed := gitTest(t, dir, "rev-parse", "HEAD")
			put(t, dir, "docs/change.md", "docs\n")
			gitTest(t, dir, "add", ".")
			gitTest(t, dir, "commit", "-qm", "docs only")
			docs := gitTest(t, dir, "rev-parse", "HEAD")
			put(t, dir, "web/src/app.ts", "export const cutover = true;\n")
			gitTest(t, dir, "add", ".")
			gitTest(t, dir, "commit", "-qm", "web change")
			webChange := gitTest(t, dir, "rev-parse", "HEAD")
			put(t, dir, "core/change.go", "next\n")
			gitTest(t, dir, "commit", "-qam", "next build")
			build := gitTest(t, dir, "rev-parse", "HEAD")
			divergedDocs := gitTest(t, dir, "commit-tree", docs+"^{tree}", "-p", base, "-m", "diverged docs")
			divergedBuild := gitTest(t, dir, "commit-tree", build+"^{tree}", "-p", base, "-m", "diverged build")
			r, err := Open(context.Background(), dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name, from, to string
				want           bool
			}{
				{"same", failed, failed, false},
				{"descendant-docs", failed, docs, false},
				{"descendant-web", docs, webChange, true},
				{"older-diff", failed, base, true},
				{"diverged-docs", failed, divergedDocs, false},
				{"diverged-build", failed, divergedBuild, true},
			} {
				got, err := r.BuildChanged(context.Background(), tc.from, tc.to)
				if err != nil || got != tc.want {
					t.Fatalf("%s = %v, %v; want %v", tc.name, got, err, tc.want)
				}
			}
			for _, id := range []string{base, failed, docs, build} {
				if ok, err := r.CommitExists(context.Background(), id); err != nil || !ok {
					t.Fatal("known commit", id, ok, err)
				}
			}
			if ok, err := r.CommitExists(context.Background(), strings.Repeat("f", len(base))); err != nil || ok {
				t.Fatal("unknown commit", ok, err)
			}
		})
	}
}

func checkFastForwardTask(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	bound, err := r.WithBranch(ctx, "theora/G-1/T-1/a1")
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "file", "forward\n")
	gitTest(t, dir, "commit", "-qam", "target")
	target := gitTest(t, dir, "rev-parse", "HEAD")
	if err := bound.FastForwardTask(ctx, path, target, base); err != nil {
		t.Fatal(err)
	}
	if head, err := bound.Head(ctx); err != nil || head != target {
		t.Fatal("task ref not advanced", head, err)
	}
	if data, err := os.ReadFile(filepath.Join(path, "file")); err != nil || string(data) != "forward\n" {
		t.Fatal("task fast-forward checkout", string(data), err)
	}
	put(t, path, "file", "dirty target\n")
	if err := bound.FastForwardTask(ctx, path, target, base); err != nil {
		t.Fatal("repeat at dirty target", err)
	}
	descendant := capture(t, r, path, 1)
	put(t, path, "file", "dirty descendant\n")
	if err := bound.FastForwardTask(ctx, path, target, base); err != nil {
		t.Fatal("descendant rejected", err)
	}
	other := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "unrelated")
	if err := bound.FastForwardTask(ctx, path, other, base); err == nil {
		t.Fatal("unrelated head accepted")
	}
	if gitTest(t, path, "rev-parse", "HEAD") != descendant {
		t.Fatal("refusal rewound task")
	}
	if data, err := os.ReadFile(filepath.Join(path, "file")); err != nil || string(data) != "dirty descendant\n" {
		t.Fatal("fast-forward discarded edits", string(data), err)
	}
}

func checkSubmitTreeObservation(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "changed\n")
	put(t, path, "new.txt", "new\n")
	if dirty, err := r.Dirty(ctx, path); err != nil || !dirty {
		t.Fatal("worktree edits not dirty", dirty, err)
	}
	index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	tree, files, err := r.SubmitTree(ctx, path, base)
	if err != nil || !reflect.DeepEqual(files, []string{"file", "new.txt"}) {
		t.Fatal("submit tree", tree, files, err)
	}
	again, names, err := r.SubmitTree(ctx, path, base)
	if err != nil || again != tree || !reflect.DeepEqual(names, files) {
		t.Fatal("unstable submit tree", again, names, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := r.SubmitTree(canceled, path, base); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) || gitTest(t, path, "rev-parse", "HEAD") != base || gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("observation changed index or head", err)
	}
	checkSubmitTreeCapture(t, r, path, base, tree)
}

func checkSubmitTreeCapture(t *testing.T, r *Repo, path, base, tree string) {
	ctx := context.Background()
	put(t, path, "new.txt", "different\n")
	changed, _, err := r.SubmitTree(ctx, path, base)
	if err != nil || changed == tree {
		t.Fatal("changed bytes not reflected", changed, err)
	}
	commit := capture(t, r, path, 1)
	if got, err := r.TaskCommitTree(ctx, commit); err != nil || got != changed {
		t.Fatal("capture differs from last submitted tree", got, err)
	}
	if _, err := r.TaskCommitTree(ctx, strings.Repeat("0", 40)); err == nil {
		t.Fatal("unknown task commit accepted")
	}
}

func checkDetachedTreeShape(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	task := taskTree(t, r, dir, base)
	put(t, task, "node/deep/child.txt", "child\n")
	directory := capture(t, r, task, 1)
	if err := os.RemoveAll(filepath.Join(task, "node")); err != nil {
		t.Fatal(err)
	}
	put(t, task, "node", "file\n")
	file := capture(t, r, task, 2)
	path := filepath.Join(dir, ".theora", "worktrees", "build")
	if err := r.AddWorktree(ctx, path, "", directory); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ head, name, body string }{{file, "node", "file\n"}, {directory, "node/deep/child.txt", "child\n"}} {
		if err := r.CheckoutDetached(ctx, path, tc.head); err != nil {
			t.Fatal("checkout shape", err)
		}
		if data, err := os.ReadFile(filepath.Join(path, tc.name)); err != nil || string(data) != tc.body {
			t.Fatal("checkout shape bytes", string(data), err)
		}
	}
	if files, err := r.ChangedFiles(ctx, directory, file); err != nil || !reflect.DeepEqual(files, []string{"node", "node/deep/child.txt"}) {
		t.Fatal("shape diff", files, err)
	}
}

func checkBoundCapture(t *testing.T, copied *Repo, dir, base, other string) {
	ctx := context.Background()
	path := taskTree(t, copied, dir, base)
	task, err := copied.WithBranch(ctx, "theora/G-1/T-1/a1")
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, "new.txt", "path-owned capture\n")
	commit := capture(t, copied, path, 1)
	if head, err := task.Head(ctx); err != nil || head != commit {
		t.Fatal("bound task did not see path-owned capture", head, err)
	}
	if head, err := copied.Head(ctx); err != nil || head != other {
		t.Fatal("capture moved handle branch", head, err)
	}
	put(t, path, "new.txt", "dirty task\n")
	for _, repo := range []*Repo{copied, task} {
		if head, err := repo.WorktreeHead(ctx, path); err != nil || head != commit {
			t.Fatal("bound worktree head", head, err)
		}
		if dirty, err := repo.Dirty(ctx, path); err != nil || !dirty {
			t.Fatal("bound worktree dirty state", dirty, err)
		}
	}
}

func moveOwnedTree(t *testing.T, r *Repo, dir, path, base string) string {
	ctx := context.Background()
	if err := r.RenameBranch(ctx, "theora/G-1/T-1/a1", "theora/G-1/T-1/a2"); err != nil {
		t.Fatal(err)
	}
	if state, err := r.TaskMoveState(ctx, path, "theora/G-1/T-1/a2"); err != nil || state.Head != base {
		t.Fatal("renamed branch cannot be inspected before owner update", state, err)
	}
	moved := filepath.Join(dir, ".theora", "worktrees", "G-1--T-1--a2")
	if err := r.MoveWorktree(ctx, path, moved); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteOwner(moved, "theora/G-1/T-1/a2"); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveOwner(path); err != nil {
		t.Fatal(err)
	}
	return moved
}

func checkSalvageCommitted(t *testing.T, r *Repo, path, base, patch string) string {
	ctx := context.Background()
	put(t, path, "committed.txt", "committed change\n")
	head := capture(t, r, path, 1)
	n, err := r.Salvage(ctx, path, base, patch)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(patch)
	if err != nil || n != len(data) || !bytes.Contains(data, []byte("+committed change")) {
		t.Fatal("committed change missing from salvage", n, string(data), err)
	}
	n, err = r.Salvage(ctx, path, head, patch)
	if err != nil || n != 0 {
		t.Fatal("empty salvage result", n, err)
	}
	data, err = os.ReadFile(patch)
	if err != nil || len(data) != 0 {
		t.Fatal("empty salvage retained previous patch", string(data), err)
	}
	if gitTest(t, path, "rev-parse", "HEAD") != head || gitTest(t, path, "status", "--porcelain") != "" {
		t.Fatal("salvage changed committed checkout")
	}
	return head
}

func checkBaseTreeFiles(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "nested/candidate", "candidate\n")
	candidate := capture(t, r, path, 1)
	put(t, dir, "main-file", "main\n")
	gitTest(t, dir, "add", "main-file")
	gitTest(t, dir, "commit", "-qm", "main side")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	integration, err := r.PrepareIntegration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := r.Merge(ctx, integration, head, candidate)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		head string
		want []string
	}{
		{base, []string{".gitignore", "file"}},
		{merged, []string{".gitignore", "file", "main-file", "nested/candidate"}},
	} {
		files, err := r.BaseTreeFiles(ctx, row.head)
		if err != nil || !reflect.DeepEqual(files, row.want) {
			t.Fatal("base tree files", files, row.want, err)
		}
	}
}

func checkChangedFileStatus(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	put(t, dir, "old name.txt", "same body for rename detection\n")
	put(t, dir, "removed.txt", "delete me\n")
	put(t, dir, "edited.txt", "before\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "seed status")
	base := gitTest(t, dir, "rev-parse", "HEAD")

	path := taskTree(t, r, dir, base)
	if err := os.Remove(filepath.Join(path, "old name.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(path, "removed.txt")); err != nil {
		t.Fatal(err)
	}
	put(t, path, "new name.txt", "same body for rename detection\n")
	put(t, path, "edited.txt", "after\n")
	put(t, path, "added.txt", "added\n")
	head := capture(t, r, path, 1)

	got, err := r.ChangedFileStatus(ctx, base, head)
	want := []FileChange{
		{Status: "M", Path: "added.txt"},
		{Status: "M", Path: "edited.txt"},
		{Status: "M", Path: "new name.txt"},
		{Status: "D", Path: "old name.txt"},
		{Status: "D", Path: "removed.txt"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedFileStatus = %#v, %v; want %#v", got, err, want)
	}
	if empty, err := r.ChangedFileStatus(ctx, head, head); err != nil || len(empty) != 0 {
		t.Fatalf("empty ChangedFileStatus = %#v, %v", empty, err)
	}
	if _, err := r.ChangedFileStatus(ctx, "HEAD", head); err == nil {
		t.Fatal("accepted non-commit revision")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.ChangedFileStatus(canceled, base, head); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ChangedFileStatus = %v", err)
	}
}

func checkTaskStateRejected(t *testing.T, r *Repo, path string) {
	ctx := context.Background()
	const branch = "theora/G-1/T-1/a1"
	t.Run("owner-only-mismatch", func(t *testing.T) {
		put(t, filepath.Dir(path), filepath.Base(path)+".owner", "theora/G-2/T-2/a1")
		defer put(t, filepath.Dir(path), filepath.Base(path)+".owner", branch)
		if _, err := r.TaskMoveState(ctx, path, branch); err != nil {
			t.Fatal("fixture registration mismatch", err)
		}
		if _, err := r.TaskState(ctx, path, branch); err == nil {
			t.Fatal("wrong owner accepted")
		}
	})
	t.Run("canceled", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := r.TaskState(canceled, path, branch); !errors.Is(err, context.Canceled) {
			t.Fatal("task state cancellation", err)
		}
	})
	t.Run("missing-path", func(t *testing.T) {
		if _, err := r.TaskState(ctx, filepath.Join(filepath.Dir(path), "absent"), branch); err == nil {
			t.Fatal("missing task path accepted")
		}
	})
	t.Run("non-task-branch", func(t *testing.T) {
		gitTest(t, path, "branch", "-m", branch, "human")
		defer gitTest(t, path, "branch", "-m", "human", branch)
		put(t, filepath.Dir(path), filepath.Base(path)+".owner", "human")
		defer put(t, filepath.Dir(path), filepath.Base(path)+".owner", branch)
		if err := r.ownedTree(ctx, path, "human"); err != nil {
			t.Fatal("fixture ownership mismatch", err)
		}
		if _, err := r.TaskState(ctx, path, "human"); err == nil {
			t.Fatal("non-task branch accepted")
		}
	})
}
