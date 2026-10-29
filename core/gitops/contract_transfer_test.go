package gitops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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

func checkDesignPublication(t *testing.T) {
	r, _, base := repository(t)
	ctx := context.Background()
	path, err := r.PrepareGoalDesign(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if gitTest(t, path, "branch", "--show-current") != "" || gitTest(t, path, "rev-parse", "HEAD") != base {
		t.Fatal("design worktree not detached at base")
	}
	body := "Design A\r\nSecond line\r\n"
	first, err := r.CommitGoalDesign(ctx, path, "g", body)
	if err != nil {
		t.Fatal(err)
	}
	wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	if hash, err := r.LatestDesignHash(ctx, "g", first); err != nil || hash != wantHash {
		t.Fatal("source hash", hash, err)
	}
	if got, err := r.FileAt(ctx, first, "docs/design/g.md"); err != nil || string(got) != "Design A\nSecond line\n" {
		t.Fatal("normalized document", string(got), err)
	}
	if got := gitTest(t, path, "show", "-s", "--format=%P%n%B", first); got != base+"\nDesign g\n\nDesign-Hash: "+wantHash {
		t.Fatal("design parent/message", got)
	}
	checkDesignHistory(t, r, path, base, first)
}

func checkDesignHistory(t *testing.T, r *Repo, path, base, first string) {
	ctx, dir := context.Background(), r.path
	put(t, path, "stale.txt", "discard\n")
	again, err := r.PrepareGoalDesign(ctx, first)
	if err != nil || again != path {
		t.Fatal("design preparation", again, err)
	}
	if _, err := os.Stat(filepath.Join(path, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("stale file retained", err)
	}
	if gitTest(t, path, "rev-parse", "HEAD") != first {
		t.Fatal("design preparation head changed")
	}
	if data, err := os.ReadFile(filepath.Join(path, "docs/design/g.md")); err != nil || string(data) != "Design A\nSecond line\n" {
		t.Fatal("design preparation bytes", string(data), err)
	}
	second, err := r.CommitGoalDesign(ctx, path, "g", "Design B\n")
	if err != nil {
		t.Fatal(err)
	}
	wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte("Design B\n")))
	gitTest(t, path, "commit", "--allow-empty", "-qm", "Design g-extra")
	head := gitTest(t, path, "rev-parse", "HEAD")
	if hash, err := r.LatestDesignHash(ctx, "g", head); err != nil || hash != wantHash {
		t.Fatal("nonexact subject erased identity", hash, err)
	}
	gitTest(t, path, "commit", "--allow-empty", "-qm", "Design g")
	head = gitTest(t, path, "rev-parse", "HEAD")
	for _, goal := range []string{"g", "absent"} {
		if hash, err := r.LatestDesignHash(ctx, goal, head); err != nil || hash != "" {
			t.Fatal("missing hash used an older publication", goal, hash, err)
		}
	}
	if gitTest(t, path, "rev-parse", second+"^") != first || gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("design changed parent or user branch")
	}
	checkDesignRejected(t, r, path, base)
}

func checkDesignRejected(t *testing.T, r *Repo, path, base string) {
	ctx := context.Background()
	before := gitTest(t, path, "rev-parse", "HEAD")
	for _, goal := range []string{"", "-g", ".", "..", "a/b", "a\\b", "a b", "a\tb", "a\rb", "a\nb"} {
		if _, err := r.CommitGoalDesign(ctx, path, goal, "invalid\n"); err == nil {
			t.Fatal("invalid goal committed", goal)
		}
		if _, err := r.LatestDesignHash(ctx, goal, base); err == nil {
			t.Fatal("invalid goal queried", goal)
		}
	}
	task := taskTree(t, r, r.path, base)
	if _, err := r.CommitGoalDesign(ctx, task, "g", "wrong location\n"); err == nil {
		t.Fatal("task path accepted for design")
	}
	if got := gitTest(t, path, "rev-parse", "HEAD"); got != before {
		t.Fatal("rejection changed design head", got)
	}
	if _, err := r.PrepareGoalDesign(ctx, strings.Repeat("a", 40)); err == nil {
		t.Fatal("unknown base accepted")
	}
}

func checkBudgetCommit(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	path, err := r.PrepareGoalDesign(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	checkBudgetWorktreeDiff(t, r, path, base)
	data, message := "{\"core_lines\":110}\n", "Budget g/t\n\nBudget-Grant: core_lines 100→110"
	commit, err := r.CommitBudget(ctx, path, []byte(data), message)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, path, "show", "-s", "--format=%P%n%B", commit); got != base+"\n"+message {
		t.Fatal("budget parent/message", got)
	}
	if files, err := r.ChangedFiles(ctx, base, commit); err != nil || !reflect.DeepEqual(files, []string{"theora.budget.json"}) {
		t.Fatal("budget files", files, err)
	}
	if got, err := r.FileAt(ctx, commit, "theora.budget.json"); err != nil || string(got) != data {
		t.Fatal("budget bytes", string(got), err)
	}
	if _, err := r.CommitBudget(ctx, taskTree(t, r, dir, base), []byte(data), message); err == nil {
		t.Fatal("task path accepted for budget")
	}
	if gitTest(t, path, "rev-parse", "HEAD") != commit || gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("budget moved wrong branch")
	}
}

func checkFastForwardTask(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	bound, err := r.WithBranch(ctx, "theora/g/t/a1")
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

func checkBudgetWorktreeDiff(t *testing.T, r *Repo, path, base string) {
	ctx := context.Background()
	put(t, path, "theora.budget.json", "untracked\n")
	args := []string{"diff", "--name-only", "-z", base, "--", "theora.budget.json"}
	if out, err := r.Local(ctx, path, args...); err != nil || out != "" {
		t.Fatal("untracked budget reported by diff", out, err)
	}
	gitTest(t, path, "add", "theora.budget.json")
	if out, err := r.Local(ctx, path, args...); err != nil || out != "theora.budget.json\x00" {
		t.Fatal("tracked budget diff", out, err)
	}
	args[3] = strings.Repeat("0", 40)
	if _, err := r.Local(ctx, path, args...); err == nil {
		t.Fatal("unknown diff base accepted")
	}
}

func checkDetachedTreeShape(t *testing.T) {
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
	task, err := copied.WithBranch(ctx, "theora/g/t/a1")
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
	if err := r.RenameBranch(ctx, "theora/g/t/a1", "theora/g/t/a2"); err != nil {
		t.Fatal(err)
	}
	if state, err := r.TaskMoveState(ctx, path, "theora/g/t/a2"); err != nil || state.Head != base {
		t.Fatal("renamed branch cannot be inspected before owner update", state, err)
	}
	moved := filepath.Join(dir, ".theora", "worktrees", "g--t--a2")
	if err := r.MoveWorktree(ctx, path, moved); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteOwner(moved, "theora/g/t/a2"); err != nil {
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

func checkTaskStateRejected(t *testing.T, r *Repo, path string) {
	ctx := context.Background()
	const branch = "theora/g/t/a1"
	t.Run("owner-only-mismatch", func(t *testing.T) {
		put(t, filepath.Dir(path), filepath.Base(path)+".owner", "theora/other/task/a1")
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
