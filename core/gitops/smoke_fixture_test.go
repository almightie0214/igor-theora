package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func checkWorktreeFiles(t *testing.T) {
	t.Parallel()
	t.Run("selection", checkWorktreeFileSelection)
	t.Run("linked and subdirectory", checkWorktreeFilesLinked)
	t.Run("no worktree", checkWorktreeFilesWithoutWorktree)
	t.Run("large list", checkWorktreeFilesLargeList)
}

func checkWorktreeFileSelection(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	for _, name := range []string{"deleted.go", "replaced/stale.go", "deps/tracked.go"} {
		put(t, dir, name, "package sample\n")
	}
	gitTest(t, dir, "add", "-f", "--", "deleted.go", "replaced/stale.go", "deps/tracked.go")
	for _, name := range []string{"deleted.go", "replaced/stale.go"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "replaced")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, ".gitignore", "deps/\n")
	put(t, dir, ".git/info/exclude", "/local.go\n")
	if err := setWorktreeFixtureExcludes(dir, "global.go\n"); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "nested/.gitignore", "/generated.go\n")
	for _, name := range []string{"deps/new.go", "global.go", "local.go", "nested/generated.go", "nested/new file.go", "replaced", "generated.go"} {
		put(t, dir, name, "new\n")
	}
	blob := gitTest(t, dir, "rev-parse", ":file")
	// An unmerged file has several index entries but only one worktree path.
	stages := "0 " + strings.Repeat("0", len(blob)) + "\tfile\n100644 " + blob + " 1\tfile\n100644 " + blob + " 2\tfile\n"
	if _, err := r.run(ctx, dir, strings.NewReader(stages), nil, "update-index", "--index-info"); err != nil {
		t.Fatal(err)
	}
	want := []string{".gitignore", "deps/tracked.go", "file", "generated.go", "nested/.gitignore", "nested/new file.go", "replaced"}
	if got, err := WorktreeFiles(ctx, dir); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("WorktreeFiles = %q, %v; want %q", got, err, want)
	}
}

func setWorktreeFixtureExcludes(root, patterns string) error {
	path := filepath.Join(root, ".git", "fixture-excludes")
	if err := os.WriteFile(path, []byte(patterns), 0600); err != nil {
		return err
	}
	_, err := gitRun(root, "config", "--local", "core.excludesFile", path)
	return err
}

func checkWorktreeFilesLinked(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	root := taskTree(t, r, dir, base)
	put(t, dir, "main-only.go", "package sample\n")
	put(t, root, "pkg/new.go", "package sample\n")
	for _, tc := range []struct {
		root string
		want []string
	}{
		{root, []string{".gitignore", "file", "pkg/new.go"}},
		{filepath.Join(root, "pkg"), []string{"new.go"}},
	} {
		if got, err := WorktreeFiles(context.Background(), tc.root); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("WorktreeFiles(%q) = %q, %v; want %q", tc.root, got, err, tc.want)
		}
	}
}

func checkWorktreeFilesWithoutWorktree(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp(testRootDir, "no-worktree-")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got, err := WorktreeFiles(ctx, dir); err == nil {
		t.Fatalf("directory outside Git accepted: %q", got)
	}
	gitTest(t, dir, "init", "--bare")
	if got, err := WorktreeFiles(ctx, dir); err == nil {
		t.Fatalf("bare repository accepted: %q", got)
	}
}

func checkWorktreeFilesLargeList(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	gitTest(t, root, "init", "--template=")
	if err := setWorktreeFixtureExcludes(root, ""); err != nil {
		t.Fatal(err)
	}
	suffix := strings.Repeat("x", 110) + ".txt"
	// These 4,600 paths produce more than 512 KiB of NUL-delimited output.
	want := make([]string, 4600)
	for i := range want {
		want[i] = fmt.Sprintf("%04d-%s", i, suffix)
		put(t, root, want[i], "")
	}
	got, err := WorktreeFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("listed %d files, want %d", len(got), len(want))
	}
	for i, name := range got {
		if name != want[i] {
			t.Fatalf("path %d = %q, want %q", i, name, want[i])
		}
	}
}

func checkCommitsBetweenReachabilityAndErrors(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	left := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "left")
	right := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "right")
	merged := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", left, "-p", right, "-m", "merge")
	for _, tc := range []struct {
		name, revision, head string
		want                 []string
	}{
		{"linear", base, left, []string{left}},
		{"same", merged, merged, nil},
		{"both-parents", base, merged, []string{left, right, merged}},
		{"exclude-first-parent", left, merged, []string{right, merged}},
		{"exclude-second-parent", right, merged, []string{left, merged}},
		{"diverged", left, right, []string{right}},
		{"older-head", merged, base, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.CommitsBetween(ctx, tc.revision, tc.head)
			if err != nil || len(got) != len(tc.want) {
				t.Fatalf("commits = %v, %v; want %v", got, err, tc.want)
			}
			for _, want := range tc.want {
				if !strings.Contains(" "+strings.Join(got, " ")+" ", " "+want+" ") {
					t.Fatalf("missing %s in %v", want, got)
				}
			}
		})
	}
	for _, tc := range []struct{ revision, head string }{
		{"--bad", merged}, {base, "HEAD"},
		{strings.Repeat("0", len(base)), merged}, {base, strings.Repeat("0", len(base))},
	} {
		if got, err := r.CommitsBetween(ctx, tc.revision, tc.head); err == nil || got != nil {
			t.Fatalf("invalid range %+v returned %v, %v", tc, got, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := r.CommitsBetween(canceled, base, merged); !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("canceled range = %v, %v", got, err)
	}
}

func checkTaskStateSequence(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "task edit\n")
	head := capture(t, r, path, 1)
	put(t, dir, "first", "first\n")
	gitTest(t, dir, "add", "first")
	gitTest(t, dir, "commit", "-qm", "first")
	first := gitTest(t, dir, "rev-parse", "HEAD")
	put(t, dir, "file", "upstream edit\n")
	gitTest(t, dir, "commit", "-qam", "conflict")
	second := gitTest(t, dir, "rev-parse", "HEAD")
	put(t, dir, "third", "third\n")
	gitTest(t, dir, "add", "third")
	gitTest(t, dir, "commit", "-qm", "third")
	third := gitTest(t, dir, "rev-parse", "HEAD")
	checkTaskStateValue(t, r, path, TaskState{Head: head})
	runSequenceConflict(t, path, first, second, third)
	if data, err := os.ReadFile(filepath.Join(path, "first")); err != nil || string(data) != "first\n" {
		t.Fatal("first commit was not applied", string(data), err)
	}
	if unmerged := gitTest(t, path, "ls-files", "--unmerged", "--", "file"); unmerged == "" {
		t.Fatal("second commit did not conflict")
	}
	marker := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "CHERRY_PICK_HEAD")
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected CHERRY_PICK_HEAD", err)
	}
	put(t, path, "file", "resolved without staging\n")
	checkSequenceState(t, r, path, head)
}

func checkSequenceState(t *testing.T, r *Repo, path, head string) {
	indexPath := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	state, err := r.TaskState(ctx, path, "theora/G-1/T-1/a1")
	if err != nil || state.Head != head || len(state.Operations) != 1 || !strings.HasPrefix(state.Operations[0], "sequencer=") {
		t.Fatal("unfinished sequence missed", state, err)
	}
	moved, err := r.TaskMoveState(ctx, path, "theora/G-1/T-1/a1")
	if err != nil || !reflect.DeepEqual(state, moved) {
		t.Fatal("move state differs", moved, err)
	}
	todo := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "sequencer/todo")
	put(t, filepath.Dir(todo), filepath.Base(todo), "changed\n")
	changed, err := r.TaskState(ctx, path, "theora/G-1/T-1/a1")
	if err != nil || reflect.DeepEqual(state, changed) {
		t.Fatal("sequence content change missed", changed, err)
	}
	after, err := os.ReadFile(indexPath)
	if err != nil || !bytes.Equal(index, after) || gitTest(t, path, "rev-parse", "HEAD") != head {
		t.Fatal("state read changed index or HEAD", err)
	}
	if data, err := os.ReadFile(filepath.Join(path, "file")); err != nil || string(data) != "resolved without staging\n" {
		t.Fatal("state read changed worktree", string(data), err)
	}
}

func checkTaskStateValue(t *testing.T, r *Repo, path string, want TaskState) {
	got, err := r.TaskState(context.Background(), path, "theora/G-1/T-1/a1")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("task state", got, want, err)
	}
}

func checkWithBranchErrors(t *testing.T, r *Repo, dir string) {
	ctx := context.Background()
	for _, branch := range []string{"missing", "bad..name"} {
		got, err := r.WithBranch(ctx, branch)
		if err == nil || got != nil {
			t.Fatalf("WithBranch(%q) = %v, %v; want error", branch, got, err)
		}
		_, openErr := Open(ctx, dir, branch)
		if openErr == nil || openErr.Error() != err.Error() {
			t.Fatalf("WithBranch(%q) error %q differs from Open error %v", branch, err, openErr)
		}
	}
	if r.branch != "main" {
		t.Fatalf("original branch changed to %q", r.branch)
	}
}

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
	if files, err := r.ChangedFiles(ctx, to, commit); err != nil || !reflect.DeepEqual(files, []string{"docs/design/added.md", "docs/design/deleted.md", "docs/design/x.md", "file", "theora.budget.json"}) {
		t.Fatal("inverse diff", files, err)
	}
	for name, want := range map[string]string{"file": "base\n", "sync": "main before landing\n", "theora.budget.json": "old budget\n", "docs/design/x.md": "old design\n", "docs/design/deleted.md": "old record\n"} {
		if got, err := r.FileAt(ctx, commit, name); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
	if _, err := r.FileAt(ctx, commit, "docs/design/added.md"); !errors.Is(err, ErrFileNotFound) {
		t.Fatal("added record returned", err)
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
	clean := filepath.Join(dir, ".theora", "worktrees", "G-1--T-2--a1")
	if err := r.AddWorktree(ctx, clean, "theora/G-1/T-2/a1", commit); err != nil {
		t.Fatal(err)
	}
	if files, err := r.MergeHead(ctx, clean, later); err != nil || len(files) != 0 {
		t.Fatal("later main merge", files, err)
	}
	for name, want := range map[string]string{"file": "base\n", "later": "later main change\n", "theora.budget.json": "old budget\n"} {
		if got, err := os.ReadFile(filepath.Join(clean, name)); err != nil || string(got) != want {
			t.Fatal(name, string(got), err)
		}
	}
	changed := filepath.Join(dir, ".theora", "worktrees", "G-1--T-3--a1")
	if err := r.AddWorktree(ctx, changed, "theora/G-1/T-3/a1", later); err != nil {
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

func checkCheckDetached(t *testing.T) {
	t.Parallel()
	for _, tree := range []string{"check", "grade"} {
		t.Run(tree, func(t *testing.T) {
			r, dir, base := repository(t)
			ctx := context.Background()
			path := filepath.Join(dir, ".theora", "worktrees", tree)
			if err := r.AddWorktree(ctx, path, "", base); err != nil {
				t.Fatal(err)
			}
			if got := gitTest(t, path, "branch", "--show-current"); got != "" {
				t.Fatal("check worktree is not detached", got)
			}
			if got := gitTest(t, path, "rev-parse", "HEAD"); got != base {
				t.Fatal("check worktree has wrong head", got)
			}
			if owner, err := os.ReadFile(path + ".owner"); err != nil || len(owner) != 0 {
				t.Fatalf("detached owner = %q, %v", owner, err)
			}
			if err := r.RemoveWorktree(ctx, path, ""); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{path, path + ".owner"} {
				if _, err := os.Lstat(name); !os.IsNotExist(err) {
					t.Fatalf("check worktree removal left %s: %v", name, err)
				}
			}
		})
	}
}

func checkBaseCheckCommit(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	for name, value := range map[string]string{"pkg/[rule].go": "original\x00blob\n", "pkg/deleted.go": "deleted original\n"} {
		put(t, dir, name, value)
	}
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "base files")
	base := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, base)
	for name, value := range map[string]string{"file": "fixed\n", "pkg/[rule].go": "fixed literal\n", "pkg/added.go": "new production\n", "pkg/regression_test.go": "candidate regression test\n", "other": "candidate change\n"} {
		put(t, path, name, value)
	}
	if err := os.Remove(filepath.Join(path, "pkg/deleted.go")); err != nil {
		t.Fatal(err)
	}
	candidate := capture(t, r, path, 1)
	put(t, path, "file", "staged candidate\n")
	gitTest(t, path, "add", "file")
	put(t, path, "file", "unstaged candidate\n")
	put(t, dir, "file", "staged user\n")
	gitTest(t, dir, "add", "file")
	put(t, dir, "file", "unstaged user\n")
	states := map[string]string{}
	indexes := map[string][]byte{}
	for _, worktree := range []string{dir, path} {
		states[worktree] = gitTest(t, worktree, "status", "--porcelain=v2", "--branch")
		index := gitTest(t, worktree, "rev-parse", "--path-format=absolute", "--git-path", "index")
		data, err := os.ReadFile(index)
		if err != nil {
			t.Fatal(err)
		}
		indexes[index] = data
	}
	refs := gitTest(t, dir, "show-ref")
	commit, err := r.BaseCheckCommit(ctx, candidate, base, []string{"file", "pkg/[rule].go", "pkg/added.go", "pkg/deleted.go"})
	if err != nil {
		t.Fatal(err)
	}
	checkBaseCheckTree(t, r, dir, candidate, commit)
	checkBaseCheckErrors(t, r, candidate, base)
	for worktree, state := range states {
		if got := gitTest(t, worktree, "status", "--porcelain=v2", "--branch"); got != state {
			t.Fatal("worktree or HEAD changed", got)
		}
	}
	for index, before := range indexes {
		if after, err := os.ReadFile(index); err != nil || !bytes.Equal(before, after) {
			t.Fatal("index changed", err)
		}
	}
	if got := gitTest(t, dir, "show-ref"); got != refs {
		t.Fatal("base check changed refs", got)
	}
	if paths, err := filepath.Glob(filepath.Join(dir, ".theora", "index-*")); err != nil || len(paths) != 0 {
		t.Fatal("temporary index remains", paths, err)
	}
}

func checkBaseCheckTree(t *testing.T, r *Repo, dir, candidate, commit string) {
	ctx := context.Background()
	if parents := gitTest(t, dir, "show", "-s", "--format=%P", commit); parents != candidate {
		t.Fatal("base check parent", parents)
	}
	for name, want := range map[string]string{"file": "base\n", "pkg/[rule].go": "original\x00blob\n", "pkg/deleted.go": "deleted original\n", "pkg/regression_test.go": "candidate regression test\n", "other": "candidate change\n"} {
		if got, err := r.FileAt(ctx, commit, name); err != nil || string(got) != want {
			t.Fatalf("base check %s = %q, %v", name, got, err)
		}
	}
	if _, err := r.FileAt(ctx, commit, "pkg/added.go"); !errors.Is(err, ErrFileNotFound) {
		t.Fatal("new production file not removed", err)
	}
}

func checkBaseCheckErrors(t *testing.T, r *Repo, candidate, base string) {
	for _, tc := range []struct {
		candidate, base string
		files           []string
	}{
		{"HEAD", base, []string{"file"}},
		{candidate, "--bad", []string{"file"}},
		{strings.Repeat("0", 40), base, []string{"file"}},
		{candidate, strings.Repeat("0", 40), []string{"file"}},
		{candidate, base, nil},
		{candidate, base, []string{"../file"}},
		{candidate, base, []string{"file\x00other"}},
		{candidate, base, []string{"pkg"}},
	} {
		if commit, err := r.BaseCheckCommit(context.Background(), tc.candidate, tc.base, tc.files); err == nil || commit != "" {
			t.Fatalf("invalid base check %+v = %q, %v", tc, commit, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if commit, err := r.BaseCheckCommit(ctx, candidate, base, []string{"file"}); !errors.Is(err, context.Canceled) || commit != "" {
		t.Fatal("base check cancellation", commit, err)
	}
}

func checkGateBaseDetached(t *testing.T) {
	t.Run("invalid-paths", func(t *testing.T) {
		t.Parallel()
		r, dir, base := repository(t)
		for _, path := range []string{
			filepath.Join(dir, ".theora", "tmp", "run-042-gate-base"),
			filepath.Join(dir, "tmp", "run-42-gate-base"),
		} {
			if err := r.AddWorktree(context.Background(), path, "", base); err == nil {
				t.Fatal("accepted invalid base worktree path")
			}
		}
	})
	for _, mode := range []string{"owned", "no-owner", "wrong-owner", "wrong-registration"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			ctx := context.Background()
			other := taskTree(t, r, dir, base)
			path := filepath.Join(dir, ".theora", "tmp", "run-42-gate-base")
			gateBaseTree(t, r, dir, path, base, mode)
			if mode == "owned" && gitTest(t, path, "branch", "--show-current") != "" {
				t.Fatal("base worktree is not detached")
			}
			reopened, err := Open(ctx, dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			err = reopened.RemoveWorktree(ctx, path, "")
			if (err != nil) != (mode != "owned") {
				t.Fatalf("base worktree removal %s: %v", mode, err)
			}
			if gitTest(t, other, "rev-parse", "HEAD") != base || gitTest(t, dir, "rev-parse", "HEAD") != base {
				t.Fatal("unrelated worktree changed")
			}
			if mode == "owned" {
				for _, name := range []string{path, path + ".owner"} {
					if _, err := os.Lstat(name); !os.IsNotExist(err) {
						t.Fatal("base worktree remains", name, err)
					}
				}
			} else if gitTest(t, path, "rev-parse", "HEAD") != base {
				t.Fatal("refused base worktree changed")
			}
		})
	}
}

func gateBaseTree(t *testing.T, r *Repo, dir, path, base, mode string) {
	if mode == "wrong-registration" {
		gitTest(t, dir, "worktree", "add", "-b", "foreign", path, base)
		put(t, dir, ".theora/tmp/run-42-gate-base.owner", "")
	} else if err := r.AddWorktree(context.Background(), path, "", base); err != nil {
		t.Fatal(err)
	}
	if mode == "no-owner" {
		if err := os.Remove(path + ".owner"); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "wrong-owner" {
		put(t, dir, ".theora/tmp/run-42-gate-base.owner", "theora/G-1/T-1/a1")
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

// 기준 저장소는 사례마다 git 다섯 번으로 새로 만들지 않고 한 번 만들어 복사한다.
type baselineRepo struct{ dir, head string }

var baselineRepository = sync.OnceValues(func() (baselineRepo, error) {
	dir := filepath.Join(testRootDir, "baseline")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return baselineRepo{}, err
	}
	for name, data := range map[string]string{".gitignore": ".theora/\nignored\n", "file": "base\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			return baselineRepo{}, err
		}
	}
	if _, err := gitRun(dir, "init", "-b", "main"); err != nil {
		return baselineRepo{}, err
	}
	// Copies of the baseline share its immutable empty excludes file.
	if err := setWorktreeFixtureExcludes(dir, ""); err != nil {
		return baselineRepo{}, err
	}
	for _, args := range [][]string{{"config", "core.autocrlf", "false"}, {"add", "-A"}, {"commit", "-m", "initial"}} {
		if _, err := gitRun(dir, args...); err != nil {
			return baselineRepo{}, err
		}
	}
	head, err := gitRun(dir, "rev-parse", "HEAD")
	return baselineRepo{dir: dir, head: head}, err
})

// 사례는 자기 임시 경로로 복사본을 받고 원본은 건드리지 않는다.
func repository(t *testing.T) (*Repo, string, string) {
	source, err := baselineRepository()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(source.dir)); err != nil {
		t.Fatal(err)
	}
	r, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	return r, dir, source.head
}

func taskTree(t *testing.T, r *Repo, dir, base string) string {
	path := filepath.Join(dir, ".theora", "worktrees", "G-1--T-1--a1")
	if err := r.AddWorktree(context.Background(), path, "theora/G-1/T-1/a1", base); err != nil {
		t.Fatal(err)
	}
	return path
}

func capture(t *testing.T, r *Repo, path string, round int) string {
	commit, err := r.Capture(context.Background(), path, Message{Summary: "implement task", Task: "G-1/T-1", Attempt: 1, Round: round})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

func checkLocalOriginUnborn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gitTest(t, dir, "init", "-b", "main")
	ctx := context.Background()
	r, _, failures := InspectProject(ctx, dir)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	if ok, err := r.AttachLocalOrigin(ctx, dir, "main"); err != nil || ok {
		t.Fatal("unborn initialization", ok, err)
	}
	if _, ok, err := r.Remote(ctx, "main"); err != nil || ok {
		t.Fatal("unborn initialization marked complete", ok, err)
	}
	put(t, dir, ".gitignore", ".theora/\n")
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "commit", "-qm", "initial")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	if ok, err := r.AttachLocalOrigin(ctx, dir, "main"); err != nil || !ok {
		t.Fatal("first commit initialization", ok, err)
	}
	if got := gitTest(t, dir, "rev-parse", "theora-local/main"); got != head {
		t.Fatal("first commit not published", got)
	}
	gitTest(t, dir, "config", "branch.main.remote", "")
	if remote, ok, err := r.Remote(ctx, "main"); err != nil || !ok || remote != "" {
		t.Fatal("existing empty remote key is not absent", remote, ok, err)
	}
}

func prepareLocalOrigin(t *testing.T, r *Repo, dir, base, mode string) string {
	origin := filepath.Join(dir, ".theora", "origin.git")
	switch mode {
	case "engine-head":
		head := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "integrated")
		gitTest(t, dir, "update-ref", "refs/theora/main", head)
		return head
	case "interrupted", "diverged", "push-address":
		gitTest(t, dir, "init", "--bare", origin)
		gitTest(t, dir, "remote", "add", "theora-local", origin)
		first := base
		if mode == "diverged" {
			first = gitTest(t, dir, "commit-tree", base+"^{tree}", "-m", "separate root")
		}
		if err := r.PushCommit(context.Background(), "theora-local", first, "main"); err != nil {
			t.Fatal(err)
		}
		if mode == "interrupted" {
			gitTest(t, dir, "config", "branch.main.merge", "refs/heads/main")
		} else if mode == "push-address" {
			gitTest(t, dir, "config", "remote.theora-local.pushurl", "https://example.invalid/owner/repo")
		}
	case "other-address":
		gitTest(t, dir, "remote", "add", "theora-local", "https://example.invalid/owner/repo")
	case "url-only":
		gitTest(t, dir, "init", "--bare", origin)
		gitTest(t, dir, "config", "remote.theora-local.url", origin)
	case "other-fetch-branch":
		gitTest(t, dir, "init", "--bare", origin)
		gitTest(t, dir, "remote", "add", "theora-local", origin)
		gitTest(t, dir, "config", "remote.theora-local.fetch", "+refs/heads/other:refs/remotes/theora-local/other")
	case "origin-file":
		put(t, dir, ".theora/origin.git", "not a repository\n")
	case "theora-file":
		put(t, dir, ".theora", "not a directory\n")
	case "not-bare":
		put(t, dir, ".theora/origin.git/not-a-repository", "keep\n")
	}
	return base
}

func checkAttachLocalOrigin(t *testing.T) {
	for _, mode := range []string{"local-head", "engine-head", "interrupted", "diverged", "other-address", "push-address", "url-only", "other-fetch-branch", "origin-file", "theora-file", "not-bare"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			ctx := context.Background()
			origin := filepath.Join(dir, ".theora", "origin.git")
			head := prepareLocalOrigin(t, r, dir, base, mode)
			before := gitTest(t, dir, "config", "--local", "--list")
			ok, err := r.AttachLocalOrigin(ctx, dir, "main")
			want := mode == "local-head" || mode == "engine-head" || mode == "interrupted"
			if ok != want || (err == nil) != want {
				t.Fatalf("attached=%v err=%v", ok, err)
			}
			if gitTest(t, dir, "rev-parse", "HEAD") != base {
				t.Fatal("initialization changed checkout head")
			}
			if !want {
				if got := gitTest(t, dir, "config", "--local", "--list"); got != before {
					t.Fatal("failed initialization wrote configuration", got)
				}
				return
			}
			if got := gitTest(t, origin, "rev-parse", "--is-bare-repository"); got != "true" {
				t.Fatal("origin is not bare", got)
			}
			if got := gitTest(t, dir, "rev-parse", "--abbrev-ref", "main@{upstream}"); got != "theora-local/main" {
				t.Fatal("upstream", got)
			}
			if got := gitTest(t, origin, "rev-parse", "refs/heads/main"); got != head {
				t.Fatal("origin head", got)
			}
			if got, err := r.IntegrationHead(ctx); err != nil || got != head {
				t.Fatal("integration head", got, err)
			}
			if mode == "engine-head" && gitTest(t, dir, "rev-parse", "refs/theora/main") != head {
				t.Fatal("initialization changed retained ref")
			}
		})
	}
}

func checkLocalOriginObjectFormat(t *testing.T) {
	for _, mode := range []string{"engine-head", "unborn"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			gitTest(t, dir, "init", "--object-format=sha256", "-b", "main")
			ctx := context.Background()
			r, _, failures := InspectProject(ctx, dir)
			if len(failures) != 0 {
				t.Fatal(failures)
			}
			origin := filepath.Join(dir, ".theora", "origin.git")
			if mode == "unborn" {
				if ok, err := r.AttachLocalOrigin(ctx, dir, "main"); ok || err != nil {
					t.Fatal("unborn", ok, err)
				}
			}
			put(t, dir, ".gitignore", ".theora/\n")
			gitTest(t, dir, "add", ".gitignore")
			gitTest(t, dir, "commit", "-qm", "initial")
			base := gitTest(t, dir, "rev-parse", "HEAD")
			head := base
			if mode == "engine-head" {
				head = gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "integrated")
				gitTest(t, dir, "update-ref", "refs/theora/main", head)
			}
			if ok, err := r.AttachLocalOrigin(ctx, dir, "main"); !ok || err != nil {
				t.Fatal("attach", ok, err)
			}
			if got := gitTest(t, origin, "rev-parse", "--show-object-format"); got != "sha256" {
				t.Fatal("origin object format", got)
			}
			if got, err := r.RemoteHead(ctx, "theora-local", "main"); err != nil || got != head {
				t.Fatal("tracking head", got, err)
			}
			if gitTest(t, dir, "rev-parse", "HEAD") != base {
				t.Fatal("checkout changed")
			}
			checkObjectFormatPush(t, r, dir, origin, head)
		})
	}
	t.Run("different-format", func(t *testing.T) {
		t.Parallel()
		checkDifferentOriginFormat(t)
	})
}

func checkDifferentOriginFormat(t *testing.T) {
	dir := t.TempDir()
	gitTest(t, dir, "init", "--object-format=sha256", "-b", "main")
	ctx := context.Background()
	r, _, failures := InspectProject(ctx, dir)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	origin := filepath.Join(dir, ".theora", "origin.git")
	gitTest(t, dir, "init", "--bare", "--object-format=sha1", origin)
	if ok, err := r.AttachLocalOrigin(ctx, dir, "main"); ok || err == nil {
		t.Fatal("different origin format accepted", ok, err)
	}
	if remote, ok, err := r.Remote(ctx, "main"); err != nil || ok {
		t.Fatal("mismatched origin marked complete", remote, ok, err)
	}
}

func checkObjectFormatPush(t *testing.T, r *Repo, dir, origin, head string) {
	ctx := context.Background()
	next := gitTest(t, dir, "commit-tree", head+"^{tree}", "-p", head, "-m", "next")
	if err := r.PushCommit(ctx, "theora-local", next, "main"); err != nil {
		t.Fatal("next push", err)
	}
	if err := r.PushCommit(ctx, "theora-local", head, "main"); err == nil {
		t.Fatal("rewind accepted")
	}
	if got := gitTest(t, origin, "rev-parse", "refs/heads/main"); got != next {
		t.Fatal("origin head", got)
	}
}

func checkLocalOriginBounds(t *testing.T) {
	for _, outer := range []string{".theora", "origin.git"} {
		t.Run(outer, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			ctx := context.Background()
			outside := filepath.Join(t.TempDir(), "outside")
			gitTest(t, filepath.Dir(outside), "init", "--bare", outside)
			link := filepath.Join(dir, ".theora")
			if outer == "origin.git" {
				link = filepath.Join(dir, ".theora", "origin.git")
				if err := os.MkdirAll(filepath.Join(dir, ".theora"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if !linkTarget(t, outside, link) {
				t.Skip("creating a link needs a privilege this platform denies")
			}
			before := gitTest(t, dir, "config", "--local", "--list")
			ok, err := r.AttachLocalOrigin(ctx, dir, "main")
			if ok || err == nil {
				t.Fatal("linked origin accepted", ok, err)
			}
			if got := gitTest(t, dir, "config", "--local", "--list"); got != before {
				t.Fatal("rejected origin wrote configuration", got)
			}
			if out := gitTest(t, outside, "for-each-ref", "--format=%(refname)"); out != "" {
				t.Fatal("published into the linked repository", out)
			}
			if gitTest(t, dir, "rev-parse", "HEAD") != base {
				t.Fatal("rejected origin changed the checkout")
			}
		})
	}
}

// A missing link end is a broken fixture, and so is a link failure on a platform that can make links.
func linkTarget(t *testing.T, target, link string) bool {
	err := os.Symlink(target, link)
	if err == nil {
		return true
	}
	for _, end := range []string{target, filepath.Dir(link)} {
		if _, statErr := os.Stat(end); statErr != nil {
			t.Fatalf("link end is missing: %s: %v", end, statErr)
		}
	}
	probe := t.TempDir()
	if probeErr := os.Symlink(probe, filepath.Join(probe, "target")); probeErr == nil {
		t.Fatalf("create link: %v", err)
	}
	return false
}
